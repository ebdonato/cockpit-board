package iconres

import (
	"fmt"
	"math"
	"strconv"
)

// parsePathData flattens SVG path data into closed polylines (one per
// subpath). Supported commands: M, L, H, V, A, Z and their relative forms.
func parsePathData(d string) ([][][2]float64, error) {
	p := pathScanner{s: d}
	var subpaths [][][2]float64
	var cur [][2]float64
	var x, y float64           // current point
	var startX, startY float64 // start of the current subpath
	flush := func() {
		if len(cur) >= 3 {
			subpaths = append(subpaths, cur)
		}
		cur = nil
	}
	lineTo := func(nx, ny float64) {
		if len(cur) == 0 {
			// Drawing after Z without a new M starts at the previous subpath start.
			cur = append(cur, [2]float64{x, y})
		}
		x, y = nx, ny
		cur = append(cur, [2]float64{x, y})
	}
	var cmd byte
	for {
		p.skipSeparators()
		if p.done() {
			break
		}
		if c := p.peek(); isPathCommand(c) {
			cmd = c
			p.i++
		} else if cmd == 0 {
			return nil, fmt.Errorf("path data must start with a command: %q", d)
		}
		rel := cmd >= 'a' && cmd <= 'z'
		var ox, oy float64
		if rel {
			ox, oy = x, y
		}
		switch cmd {
		case 'M', 'm':
			nx, ny, err := p.pair()
			if err != nil {
				return nil, err
			}
			flush()
			x, y = ox+nx, oy+ny
			startX, startY = x, y
			cur = append(cur, [2]float64{x, y})
			// Extra coordinate pairs after a moveto are implicit linetos.
			if rel {
				cmd = 'l'
			} else {
				cmd = 'L'
			}
		case 'L', 'l':
			nx, ny, err := p.pair()
			if err != nil {
				return nil, err
			}
			lineTo(ox+nx, oy+ny)
		case 'H', 'h':
			nx, err := p.number()
			if err != nil {
				return nil, err
			}
			lineTo(ox+nx, y)
		case 'V', 'v':
			ny, err := p.number()
			if err != nil {
				return nil, err
			}
			lineTo(x, oy+ny)
		case 'A', 'a':
			rx, ry, err := p.pair()
			if err != nil {
				return nil, err
			}
			rot, err := p.number()
			if err != nil {
				return nil, err
			}
			large, err := p.flag()
			if err != nil {
				return nil, err
			}
			sweep, err := p.flag()
			if err != nil {
				return nil, err
			}
			nx, ny, err := p.pair()
			if err != nil {
				return nil, err
			}
			nx, ny = ox+nx, oy+ny
			if len(cur) == 0 {
				cur = append(cur, [2]float64{x, y})
			}
			cur = appendArc(cur, x, y, rx, ry, rot, large, sweep, nx, ny)
			x, y = nx, ny
		case 'Z', 'z':
			flush()
			x, y = startX, startY
			cmd = 0
		default:
			return nil, fmt.Errorf("unsupported path command %q", cmd)
		}
	}
	flush()
	if len(subpaths) == 0 {
		return nil, fmt.Errorf("path has no fillable subpaths: %q", d)
	}
	return subpaths, nil
}

func isPathCommand(c byte) bool {
	switch c {
	case 'M', 'm', 'L', 'l', 'H', 'h', 'V', 'v', 'A', 'a', 'Z', 'z',
		'C', 'c', 'S', 's', 'Q', 'q', 'T', 't':
		return true
	}
	return false
}

type pathScanner struct {
	s string
	i int
}

func (p *pathScanner) done() bool { return p.i >= len(p.s) }
func (p *pathScanner) peek() byte { return p.s[p.i] }

func (p *pathScanner) skipSeparators() {
	for p.i < len(p.s) {
		switch p.s[p.i] {
		case ' ', '\t', '\n', '\r', ',':
			p.i++
		default:
			return
		}
	}
}

func (p *pathScanner) number() (float64, error) {
	p.skipSeparators()
	start := p.i
	if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
		p.i++
	}
	seenDot, seenDigit := false, false
	for p.i < len(p.s) {
		c := p.s[p.i]
		switch {
		case c >= '0' && c <= '9':
			seenDigit = true
			p.i++
		case c == '.' && !seenDot:
			seenDot = true
			p.i++
		case (c == 'e' || c == 'E') && seenDigit:
			p.i++
			if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
				p.i++
			}
		default:
			goto end
		}
	}
end:
	if !seenDigit {
		return 0, fmt.Errorf("invalid number in path data at offset %d: %q", start, p.s)
	}
	return strconv.ParseFloat(p.s[start:p.i], 64)
}

func (p *pathScanner) pair() (float64, float64, error) {
	a, err := p.number()
	if err != nil {
		return 0, 0, err
	}
	b, err := p.number()
	if err != nil {
		return 0, 0, err
	}
	return a, b, nil
}

// flag reads an arc flag, which may be written without separators ("01").
func (p *pathScanner) flag() (bool, error) {
	p.skipSeparators()
	if p.done() {
		return false, fmt.Errorf("missing arc flag in path data: %q", p.s)
	}
	switch p.s[p.i] {
	case '0':
		p.i++
		return false, nil
	case '1':
		p.i++
		return true, nil
	}
	return false, fmt.Errorf("invalid arc flag at offset %d: %q", p.i, p.s)
}

// arcSegmentsPerRadian sets arc flattening density (~100 segments per full
// turn): even a 128 px radius deviates from the true curve by under 0.1 px.
const arcSegmentsPerRadian = 16

// appendArc flattens an SVG elliptical arc from (x1,y1) to (x2,y2) into
// points appended to pts (the start point is assumed already present),
// following the endpoint-to-center conversion in SVG 1.1 appendix F.6.5.
func appendArc(pts [][2]float64, x1, y1, rx, ry, rotDeg float64, large, sweep bool, x2, y2 float64) [][2]float64 {
	if x1 == x2 && y1 == y2 {
		return pts
	}
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx == 0 || ry == 0 {
		return append(pts, [2]float64{x2, y2})
	}
	phi := rotDeg * math.Pi / 180
	cosPhi, sinPhi := math.Cos(phi), math.Sin(phi)

	dx2, dy2 := (x1-x2)/2, (y1-y2)/2
	x1p := cosPhi*dx2 + sinPhi*dy2
	y1p := -sinPhi*dx2 + cosPhi*dy2

	// Scale up radii that are too small to reach the endpoint.
	if lambda := (x1p*x1p)/(rx*rx) + (y1p*y1p)/(ry*ry); lambda > 1 {
		s := math.Sqrt(lambda)
		rx, ry = rx*s, ry*s
	}

	num := rx*rx*ry*ry - rx*rx*y1p*y1p - ry*ry*x1p*x1p
	den := rx*rx*y1p*y1p + ry*ry*x1p*x1p
	coef := 0.0
	if den > 0 && num > 0 {
		coef = math.Sqrt(num / den)
	}
	if large == sweep {
		coef = -coef
	}
	cxp := coef * rx * y1p / ry
	cyp := -coef * ry * x1p / rx
	cx := cosPhi*cxp - sinPhi*cyp + (x1+x2)/2
	cy := sinPhi*cxp + cosPhi*cyp + (y1+y2)/2

	ux, uy := (x1p-cxp)/rx, (y1p-cyp)/ry
	vx, vy := (-x1p-cxp)/rx, (-y1p-cyp)/ry
	theta1 := math.Atan2(uy, ux)
	dTheta := math.Atan2(ux*vy-uy*vx, ux*vx+uy*vy)
	if !sweep && dTheta > 0 {
		dTheta -= 2 * math.Pi
	} else if sweep && dTheta < 0 {
		dTheta += 2 * math.Pi
	}

	n := int(math.Ceil(math.Abs(dTheta) * arcSegmentsPerRadian))
	if n < 1 {
		n = 1
	}
	for i := 1; i < n; i++ {
		t := theta1 + dTheta*float64(i)/float64(n)
		ex, ey := rx*math.Cos(t), ry*math.Sin(t)
		pts = append(pts, [2]float64{cosPhi*ex - sinPhi*ey + cx, sinPhi*ex + cosPhi*ey + cy})
	}
	return append(pts, [2]float64{x2, y2})
}

// pointInPath tests a point against all subpaths together, using the
// even-odd rule when evenOdd is set and the nonzero winding rule otherwise.
func pointInPath(px, py float64, subpaths [][][2]float64, evenOdd bool) bool {
	crossings, winding := 0, 0
	for _, pts := range subpaths {
		n := len(pts)
		j := n - 1
		for i := 0; i < n; i++ {
			// Edge from pts[j] to pts[i].
			xi, yi := pts[i][0], pts[i][1]
			xj, yj := pts[j][0], pts[j][1]
			if ((yi > py) != (yj > py)) && (px < (xj-xi)*(py-yi)/(yj-yi)+xi) {
				crossings++
				if yi > yj {
					winding++
				} else {
					winding--
				}
			}
			j = i
		}
	}
	if evenOdd {
		return crossings%2 == 1
	}
	return winding != 0
}

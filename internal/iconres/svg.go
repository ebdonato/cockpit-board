package iconres

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"io"
	"math"
	"strconv"
	"strings"
)

type svgDoc struct {
	ViewBoxW float64
	ViewBoxH float64
	Shapes   []svgShape
}

type svgShapeKind int

const (
	shapeRect svgShapeKind = iota
	shapeCircle
	// shapePath is any outline made of closed polylines: a <path> or a <polygon>
	// (a polygon is a path with a single subpath).
	shapePath
)

type svgShape struct {
	Kind        svgShapeKind
	X, Y, W, H  float64
	RX, RY      float64
	CX, CY, R   float64
	Subpaths    [][][2]float64
	EvenOdd     bool
	Fill        *color.NRGBA
	Stroke      *color.NRGBA
	StrokeWidth float64
}

// RenderSVGToRGBA parses a geometric SVG (rect, polygon, circle, path) and renders it to
// an anti-aliased size x size RGBA image using 4x4 supersampling.
func RenderSVGToRGBA(svgBytes []byte, size int) (*image.RGBA, error) {
	if size <= 0 {
		return nil, fmt.Errorf("invalid icon size %d", size)
	}
	doc, err := parseSVG(svgBytes)
	if err != nil {
		return nil, err
	}

	const ss = 4
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	scaleX := doc.ViewBoxW / float64(size)
	scaleY := doc.ViewBoxH / float64(size)

	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var rSum, gSum, bSum, aSum float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := (float64(px) + (float64(sx)+0.5)/float64(ss)) * scaleX
					y := (float64(py) + (float64(sy)+0.5)/float64(ss)) * scaleY
					sr, sg, sb, sa := sampleDoc(doc, x, y)
					rSum += sr
					gSum += sg
					bSum += sb
					aSum += sa
				}
			}
			const inv = 1.0 / float64(ss*ss)
			a := aSum * inv
			var r, g, b float64
			if a > 1e-6 {
				r = (rSum * inv) / a
				g = (gSum * inv) / a
				b = (bSum * inv) / a
			}
			img.SetRGBA(px, py, color.RGBA{
				R: clampByte(r * a * 255.0),
				G: clampByte(g * a * 255.0),
				B: clampByte(b * a * 255.0),
				A: clampByte(a * 255.0),
			})
		}
	}
	return img, nil
}

func clampByte(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(math.Round(v))
}

// sampleDoc returns premultiplied linear-ish RGBA in [0,1].
func sampleDoc(doc *svgDoc, x, y float64) (r, g, b, a float64) {
	for i := range doc.Shapes {
		sh := &doc.Shapes[i]
		if sh.Fill != nil && pointInShapeFill(sh, x, y) {
			r, g, b, a = overPremul(r, g, b, a, *sh.Fill)
		}
		if sh.Stroke != nil && sh.StrokeWidth > 0 && pointInShapeStroke(sh, x, y) {
			r, g, b, a = overPremul(r, g, b, a, *sh.Stroke)
		}
	}
	return r, g, b, a
}

func overPremul(dr, dg, db, da float64, src color.NRGBA) (float64, float64, float64, float64) {
	sa := float64(src.A) / 255.0
	sr := (float64(src.R) / 255.0) * sa
	sg := (float64(src.G) / 255.0) * sa
	sb := (float64(src.B) / 255.0) * sa
	inv := 1.0 - sa
	return sr + dr*inv, sg + dg*inv, sb + db*inv, sa + da*inv
}

func pointInShapeFill(sh *svgShape, x, y float64) bool {
	switch sh.Kind {
	case shapeRect:
		return sdfRoundedRect(x, y, sh.X, sh.Y, sh.W, sh.H, sh.RX, sh.RY) <= 0
	case shapeCircle:
		dx := x - sh.CX
		dy := y - sh.CY
		return dx*dx+dy*dy <= sh.R*sh.R
	case shapePath:
		return pointInPath(x, y, sh.Subpaths, sh.EvenOdd)
	default:
		return false
	}
}

func pointInShapeStroke(sh *svgShape, x, y float64) bool {
	half := sh.StrokeWidth * 0.5
	switch sh.Kind {
	case shapeRect:
		d := math.Abs(sdfRoundedRect(x, y, sh.X, sh.Y, sh.W, sh.H, sh.RX, sh.RY))
		return d <= half
	case shapeCircle:
		d := math.Abs(math.Hypot(x-sh.CX, y-sh.CY) - sh.R)
		return d <= half
	case shapePath:
		// Only <polygon> reaches here: parseSVG rejects stroke on <path>.
		for _, pts := range sh.Subpaths {
			n := len(pts)
			if n < 2 {
				continue
			}
			for i := 0; i < n; i++ {
				a := pts[i]
				b := pts[(i+1)%n]
				if distPointToSegment(x, y, a[0], a[1], b[0], b[1]) <= half {
					return true
				}
			}
		}
		return false
	default:
		return false
	}
}

func sdfRoundedRect(px, py, rx0, ry0, w, h, cornerRX, cornerRY float64) float64 {
	r := math.Min(math.Max(cornerRX, cornerRY), math.Min(w, h)*0.5)
	cx := rx0 + w*0.5
	cy := ry0 + h*0.5
	hx := w*0.5 - r
	hy := h*0.5 - r
	qx := math.Abs(px-cx) - hx
	qy := math.Abs(py-cy) - hy
	ox := math.Max(qx, 0)
	oy := math.Max(qy, 0)
	return math.Hypot(ox, oy) + math.Min(math.Max(qx, qy), 0) - r
}

func distPointToSegment(px, py, ax, ay, bx, by float64) float64 {
	vx := bx - ax
	vy := by - ay
	wx := px - ax
	wy := py - ay
	c1 := vx*wx + vy*wy
	if c1 <= 0 {
		return math.Hypot(px-ax, py-ay)
	}
	c2 := vx*vx + vy*vy
	if c2 <= c1 {
		return math.Hypot(px-bx, py-by)
	}
	t := c1 / c2
	return math.Hypot(px-(ax+t*vx), py-(ay+t*vy))
}

func parseSVG(svgBytes []byte) (*svgDoc, error) {
	dec := xml.NewDecoder(bytes.NewReader(svgBytes))
	doc := &svgDoc{ViewBoxW: 256, ViewBoxH: 256}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse svg xml: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		attrs := make(map[string]string, len(se.Attr))
		for _, a := range se.Attr {
			attrs[a.Name.Local] = strings.TrimSpace(a.Value)
		}
		switch se.Name.Local {
		case "svg":
			if vb := attrs["viewBox"]; vb != "" {
				fields := strings.Fields(strings.ReplaceAll(vb, ",", " "))
				if len(fields) == 4 {
					if w, err := strconv.ParseFloat(fields[2], 64); err == nil && w > 0 {
						doc.ViewBoxW = w
					}
					if h, err := strconv.ParseFloat(fields[3], 64); err == nil && h > 0 {
						doc.ViewBoxH = h
					}
				}
			}
		case "rect":
			sh := svgShape{
				Kind:        shapeRect,
				X:           parseFloatAttr(attrs, "x"),
				Y:           parseFloatAttr(attrs, "y"),
				W:           parseFloatAttr(attrs, "width"),
				H:           parseFloatAttr(attrs, "height"),
				RX:          parseFloatAttr(attrs, "rx"),
				RY:          parseFloatAttr(attrs, "ry"),
				Fill:        parseColorAttr(attrs["fill"]),
				Stroke:      parseColorAttr(attrs["stroke"]),
				StrokeWidth: parseFloatAttr(attrs, "stroke-width"),
			}
			doc.Shapes = append(doc.Shapes, sh)
		case "circle":
			sh := svgShape{
				Kind:        shapeCircle,
				CX:          parseFloatAttr(attrs, "cx"),
				CY:          parseFloatAttr(attrs, "cy"),
				R:           parseFloatAttr(attrs, "r"),
				Fill:        parseColorAttr(attrs["fill"]),
				Stroke:      parseColorAttr(attrs["stroke"]),
				StrokeWidth: parseFloatAttr(attrs, "stroke-width"),
			}
			doc.Shapes = append(doc.Shapes, sh)
		case "polygon":
			pts, err := parsePoints(attrs["points"])
			if err != nil {
				return nil, err
			}
			// A polygon is a single-subpath path. It keeps the even-odd parity test
			// the renderer has always used for polygons (fill-rule is not read).
			sh := svgShape{
				Kind:        shapePath,
				Subpaths:    [][][2]float64{pts},
				EvenOdd:     true,
				Fill:        parseColorAttr(attrs["fill"]),
				Stroke:      parseColorAttr(attrs["stroke"]),
				StrokeWidth: parseFloatAttr(attrs, "stroke-width"),
			}
			doc.Shapes = append(doc.Shapes, sh)
		case "path":
			if s := strings.ToLower(attrs["stroke"]); s != "" && s != "none" {
				return nil, fmt.Errorf("stroke on <path> is not supported (stroke=%q): outline the stroke as a filled path", attrs["stroke"])
			}
			subpaths, err := parsePathData(attrs["d"])
			if err != nil {
				return nil, err
			}
			doc.Shapes = append(doc.Shapes, svgShape{
				Kind:     shapePath,
				Subpaths: subpaths,
				EvenOdd:  strings.EqualFold(attrs["fill-rule"], "evenodd"),
				Fill:     parseColorAttr(attrs["fill"]),
			})
		}
	}
	if len(doc.Shapes) == 0 {
		return nil, fmt.Errorf("svg contains no supported geometric shapes")
	}
	return doc, nil
}

func parseFloatAttr(attrs map[string]string, key string) float64 {
	v, ok := attrs[key]
	if !ok || v == "" {
		return 0
	}
	f, _ := strconv.ParseFloat(v, 64)
	return f
}

func parsePoints(raw string) ([][2]float64, error) {
	cleaned := strings.ReplaceAll(raw, ",", " ")
	fields := strings.Fields(cleaned)
	if len(fields) < 6 || len(fields)%2 != 0 {
		return nil, fmt.Errorf("invalid polygon points %q", raw)
	}
	pts := make([][2]float64, 0, len(fields)/2)
	for i := 0; i < len(fields); i += 2 {
		x, err1 := strconv.ParseFloat(fields[i], 64)
		y, err2 := strconv.ParseFloat(fields[i+1], 64)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("invalid polygon coordinate pair %q,%q", fields[i], fields[i+1])
		}
		pts = append(pts, [2]float64{x, y})
	}
	return pts, nil
}

func parseColorAttr(raw string) *color.NRGBA {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" || s == "none" || s == "transparent" {
		return nil
	}
	if strings.HasPrefix(s, "#") {
		hex := s[1:]
		if len(hex) == 3 {
			hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
		}
		if len(hex) == 6 {
			v, err := strconv.ParseUint(hex, 16, 32)
			if err != nil {
				return nil
			}
			return &color.NRGBA{
				R: uint8((v >> 16) & 0xff),
				G: uint8((v >> 8) & 0xff),
				B: uint8(v & 0xff),
				A: 0xff,
			}
		}
	}
	return nil
}

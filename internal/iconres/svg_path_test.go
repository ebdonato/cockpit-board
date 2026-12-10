package iconres_test

import (
	"bytes"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ebdonato/cockpit-board/internal/iconres"
)

func render(t *testing.T, svg string, size int) *image.RGBA {
	t.Helper()
	img, err := iconres.RenderSVGToRGBA([]byte(svg), size)
	if err != nil {
		t.Fatalf("RenderSVGToRGBA: %v", err)
	}
	return img
}

func alphaAt(img *image.RGBA, x, y int) uint8 {
	return img.RGBAAt(x, y).A
}

const squareWithHoleEvenOdd = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">` +
	`<path fill="#ff0000" fill-rule="evenodd" d="M10,10 L90,10 L90,90 L10,90 Z M30,30 L70,30 L70,70 L30,70 Z"/></svg>`

func TestPathEvenOddHoleIsTransparent(t *testing.T) {
	img := render(t, squareWithHoleEvenOdd, 100)
	if a := alphaAt(img, 50, 50); a != 0 {
		t.Errorf("center alpha = %d, want 0 (hole)", a)
	}
	c := img.RGBAAt(20, 50)
	if c.A != 255 || c.R != 255 || c.G != 0 || c.B != 0 {
		t.Errorf("border pixel = %+v, want opaque red", c)
	}
	if a := alphaAt(img, 5, 5); a != 0 {
		t.Errorf("outside alpha = %d, want 0", a)
	}
}

func TestPathArcFillsSemicircle(t *testing.T) {
	// Upper half-disc centered at (50,60), radius 40: arc from (10,60) to (90,60)
	// over the top (sweep=1 in SVG's y-down space), closed by the diameter.
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">` +
		`<path fill="#00ff00" d="M10,60 A40,40 0 0 1 90,60 Z"/></svg>`
	img := render(t, svg, 100)
	// Inside the half-disc, near the arc but not on the chord.
	if a := alphaAt(img, 50, 25); a != 255 {
		t.Errorf("inside semicircle alpha = %d, want 255", a)
	}
	if a := alphaAt(img, 22, 40); a != 255 {
		t.Errorf("inside semicircle near arc alpha = %d, want 255", a)
	}
	// Inside the chord's bounding box but outside the curve: a straight-line
	// path would wrongly cover these.
	if a := alphaAt(img, 14, 26); a != 0 {
		t.Errorf("outside arc corner alpha = %d, want 0", a)
	}
	// Below the diameter.
	if a := alphaAt(img, 50, 75); a != 0 {
		t.Errorf("below diameter alpha = %d, want 0", a)
	}
}

func TestPathHVAndRelativeCommandsMatchAbsoluteEquivalent(t *testing.T) {
	wrap := func(d string) string {
		return `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">` +
			`<path fill="#ff0000" fill-rule="evenodd" d="` + d + `"/></svg>`
	}
	want := render(t, squareWithHoleEvenOdd, 100)
	for name, d := range map[string]string{
		"absolute H/V": `M10,10 H90 V90 H10 Z M30,30 H70 V70 H30 Z`,
		"relative":     `m10,10 l80,0 l0,80 l-80,0 z m20,20 h40 v40 h-40 z`,
		"implicit lineto after m and packed numbers": `m10 10 80 0 0 80-80 0z M30 30 70 30 70 70 30 70z`,
	} {
		t.Run(name, func(t *testing.T) {
			got := render(t, wrap(d), 100)
			if !bytes.Equal(got.Pix, want.Pix) {
				t.Errorf("path %q rendered differently from its absolute M/L equivalent", d)
			}
		})
	}
	// Relative arc: same upper half-disc as TestPathArcFillsSemicircle.
	arc := render(t, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">`+
		`<path fill="#00ff00" d="M10,60 a40,40 0 0,1 80,0 z"/></svg>`, 100)
	if a := alphaAt(arc, 50, 25); a != 255 {
		t.Errorf("relative arc: inside alpha = %d, want 255", a)
	}
	if a := alphaAt(arc, 14, 26); a != 0 {
		t.Errorf("relative arc: outside alpha = %d, want 0", a)
	}
}

func TestTitleAndDescDoNotAffectRendering(t *testing.T) {
	const body = `<path fill="#ff0000" fill-rule="evenodd" d="M10,10 L90,10 L90,90 L10,90 Z M30,30 L70,30 L70,70 L30,70 Z"/>` +
		`<circle fill="#0000ff" cx="50" cy="50" r="8"/>`
	plain := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">` + body + `</svg>`
	titled := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><title>Cockpit</title><desc>logo</desc>` + body + `</svg>`
	a := render(t, plain, 64)
	b := render(t, titled, 64)
	if !bytes.Equal(a.Pix, b.Pix) {
		t.Fatal("SVG with <title>/<desc> rendered differently from the same SVG without them")
	}
}

func TestKitSmallSymbolRendersSlotsBodyAndBall(t *testing.T) {
	svg, err := os.ReadFile(filepath.Join(repoRoot(t), "docs", "logo", "kit", "master", "cockpit-symbol-small.svg"))
	if err != nil {
		t.Fatalf("read kit symbol: %v", err)
	}
	img, err := iconres.RenderSVGToRGBA(svg, 256)
	if err != nil {
		t.Fatalf("RenderSVGToRGBA: %v", err)
	}
	// viewBox is 256x256, so user units map 1:1 to pixels.
	checks := []struct {
		name string
		x, y int
		want color.RGBA // A==0 means "transparent", colour ignored
	}{
		{"center of the 1st gear slot (top-left)", 74, 90, color.RGBA{}},
		{"center of the crossbar of the grid", 128, 124, color.RGBA{}},
		{"hexagon body (Azul Box) left of the grid", 30, 128, color.RGBA{0x0F, 0x1F, 0x3A, 0xFF}},
		{"hexagon body (Azul Box) between slots", 101, 80, color.RGBA{0x0F, 0x1F, 0x3A, 0xFF}},
		{"center of the ball (Amarelo Marcha)", 182, 170, color.RGBA{0xEA, 0xB3, 0x08, 0xFF}},
		{"frame corner outside the hexagon", 2, 2, color.RGBA{}},
	}
	for _, c := range checks {
		got := img.RGBAAt(c.x, c.y)
		if c.want.A == 0 {
			if got.A > 8 {
				t.Errorf("%s (%d,%d): alpha = %d, want ~0", c.name, c.x, c.y, got.A)
			}
			continue
		}
		if !near(got, c.want, 3) {
			t.Errorf("%s (%d,%d): got %+v, want ~%+v", c.name, c.x, c.y, got, c.want)
		}
	}
}

func near(a, b color.RGBA, tol int) bool {
	d := func(x, y uint8) bool { v := int(x) - int(y); return v >= -tol && v <= tol }
	return d(a.R, b.R) && d(a.G, b.G) && d(a.B, b.B) && d(a.A, b.A)
}

func TestPathNonZeroSameDirectionSubpathsFillSolid(t *testing.T) {
	const d = `M10,10 L90,10 L90,90 L10,90 Z M30,30 L70,30 L70,70 L30,70 Z`
	for name, attr := range map[string]string{
		"explicit nonzero": ` fill-rule="nonzero"`,
		"default rule":     ``,
	} {
		t.Run(name, func(t *testing.T) {
			svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">` +
				`<path fill="#ff0000"` + attr + ` d="` + d + `"/></svg>`
			img := render(t, svg, 100)
			if a := alphaAt(img, 50, 50); a != 255 {
				t.Errorf("center alpha = %d, want 255 (filled)", a)
			}
			if a := alphaAt(img, 20, 50); a != 255 {
				t.Errorf("border alpha = %d, want 255", a)
			}
		})
	}
}

func TestPathWithStrokeIsRejectedAsUnsupported(t *testing.T) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">` +
		`<path fill="#ff0000" stroke="#000000" stroke-width="4" d="M10,10 L90,10 L90,90 Z"/></svg>`
	_, err := iconres.RenderSVGToRGBA([]byte(svg), 32)
	if err == nil {
		t.Fatal("RenderSVGToRGBA accepted a stroked path, want an unsupported-stroke error")
	}
	if !strings.Contains(err.Error(), "stroke") || !strings.Contains(err.Error(), "not supported") {
		t.Errorf("error = %q, want it to say path stroke is not supported", err)
	}
}

func TestPathWithoutStrokeOrWithStrokeNoneRenders(t *testing.T) {
	for _, attr := range []string{``, ` stroke="none"`, ` stroke="NONE"`, ` stroke=""`} {
		svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">` +
			`<path fill="#ff0000"` + attr + ` d="M10,10 L90,10 L90,90 Z"/></svg>`
		if _, err := iconres.RenderSVGToRGBA([]byte(svg), 32); err != nil {
			t.Errorf("path with%s: RenderSVGToRGBA: %v", attr, err)
		}
	}
}

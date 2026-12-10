package iconres_test

import (
	"bytes"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/ebdonato/cockpit-board/internal/iconres"
)

var (
	azulBox      = color.RGBA{0x0F, 0x1F, 0x3A, 0xFF}
	amareloMarch = color.RGBA{0xEA, 0xB3, 0x08, 0xFF}
	branco       = color.RGBA{0xFF, 0xFF, 0xFF, 0xFF}
)

func readRepoFile(t *testing.T, parts ...string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(append([]string{repoRoot(t)}, parts...)...))
	if err != nil {
		t.Fatalf("read %s: %v", filepath.Join(parts...), err)
	}
	return b
}

func primaryIconSource(t *testing.T) []byte {
	return readRepoFile(t, "assets", "icon", "cockpit-icon.svg")
}

func plateIconSource(t *testing.T) []byte {
	return readRepoFile(t, "assets", "icon", "cockpit-icon-plate.svg")
}

func TestPrimaryIconSourceIsTheKitSmallColourSymbol(t *testing.T) {
	kit := readRepoFile(t, "docs", "logo", "kit", "master", "cockpit-symbol-small.svg")
	if !bytes.Equal(primaryIconSource(t), kit) {
		t.Fatal("assets/icon/cockpit-icon.svg is not a byte-for-byte copy of docs/logo/kit/master/cockpit-symbol-small.svg")
	}
}

func TestPrimaryIconAt256HasOpenSlotBodyBallAndTransparentCorner(t *testing.T) {
	img := render(t, string(primaryIconSource(t)), 256)
	if a := img.RGBAAt(74, 90).A; a > 8 {
		t.Errorf("center of a gear slot alpha = %d, want transparent", a)
	}
	if a := img.RGBAAt(2, 2).A; a > 8 {
		t.Errorf("frame corner alpha = %d, want transparent", a)
	}
	if got := img.RGBAAt(30, 128); !near(got, azulBox, 3) {
		t.Errorf("hexagon body = %+v, want ~#0F1F3A", got)
	}
	if got := img.RGBAAt(182, 170); !near(got, amareloMarch, 3) {
		t.Errorf("ball center = %+v, want ~#EAB308", got)
	}
}

func TestPrimaryIconAt16KeepsATransparentPixelInsideTheHexagon(t *testing.T) {
	img := render(t, string(primaryIconSource(t)), 16)
	// The hexagon spans x 1..255, y 18..238 in a 256 viewBox; the grid lives in
	// x 57..199, y 57..191. At 16 px that is roughly pixels 3..12 x 3..12.
	for y := 3; y <= 12; y++ {
		for x := 3; x <= 12; x++ {
			if img.RGBAAt(x, y).A < 64 {
				return
			}
		}
	}
	t.Fatal("no (near-)transparent pixel inside the hexagon at 16 px: the slots vanished")
}

func TestPlateIconSourceDoesNotDependOnTransform(t *testing.T) {
	src := plateIconSource(t)
	if bytes.Contains(src, []byte("transform")) {
		t.Fatal("assets/icon/cockpit-icon-plate.svg uses transform, which the Go renderer does not support")
	}
}

func TestPlateIconRendersAzulBoxPlateWithWhiteHexagonAndYellowBall(t *testing.T) {
	img := render(t, string(plateIconSource(t)), 256)
	// Inner corners of the plate (inside the rounded corner, outside the symbol).
	for _, p := range [][2]int{{30, 30}, {225, 30}, {30, 225}, {225, 225}} {
		if got := img.RGBAAt(p[0], p[1]); !near(got, azulBox, 3) {
			t.Errorf("plate inner corner (%d,%d) = %+v, want ~#0F1F3A", p[0], p[1], got)
		}
	}
	// Hexagon body left of the grid: symbol x=30,y=128 -> 48+0.625*30, 48+0.625*128.
	if got := img.RGBAAt(66, 128); !near(got, branco, 3) {
		t.Errorf("hexagon body = %+v, want ~#FFFFFF", got)
	}
	// Ball center: symbol (182,170) -> (161.75, 154.25).
	if got := img.RGBAAt(161, 154); !near(got, amareloMarch, 3) {
		t.Errorf("ball center = %+v, want ~#EAB308", got)
	}
	// Gear slot shows the plate through: symbol (74,90) -> (94.25, 104.25).
	if got := img.RGBAAt(94, 104); !near(got, azulBox, 3) {
		t.Errorf("gear slot = %+v, want plate colour ~#0F1F3A", got)
	}
	// Outside the rounded corner is transparent.
	if a := img.RGBAAt(1, 1).A; a > 8 {
		t.Errorf("outer corner alpha = %d, want transparent", a)
	}
}

func TestWebPublicIconsAreWhatTheGeneratorBuildsFromBothSources(t *testing.T) {
	primary := primaryIconSource(t)
	icons, err := iconres.BuildWebIcons(primary, plateIconSource(t))
	if err != nil {
		t.Fatalf("BuildWebIcons: %v", err)
	}
	if !bytes.Equal(readRepoFile(t, "web", "public", "favicon.svg"), primary) {
		t.Error("web/public/favicon.svg is not byte-for-byte the primary icon source")
	}
	if !bytes.Equal(icons.FaviconSVG, primary) {
		t.Error("BuildWebIcons FaviconSVG is not byte-for-byte the primary icon source")
	}
	if !bytes.Equal(readRepoFile(t, "web", "public", "favicon.ico"), icons.FaviconICO) {
		t.Error("web/public/favicon.ico differs from what the generator builds: run go run ./tools/genicon")
	}
	if !bytes.Equal(readRepoFile(t, "web", "public", "apple-touch-icon.png"), icons.AppleTouchPNG) {
		t.Error("web/public/apple-touch-icon.png differs from what the generator builds: run go run ./tools/genicon")
	}
}

func TestAppleTouchIconIsThePlateAtAppleTouchIconSize(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(readRepoFile(t, "web", "public", "apple-touch-icon.png")))
	if err != nil {
		t.Fatalf("decode apple-touch-icon.png: %v", err)
	}
	const size = iconres.AppleTouchIconSize
	if img.Bounds().Dx() != size || img.Bounds().Dy() != size {
		t.Fatalf("size = %v, want %dx%d", img.Bounds(), size, size)
	}
	rgba := func(x, y int) color.RGBA {
		return color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
	}
	// AppleTouchIconSize/256 (180/256) scale: plate inner corner (30,30) -> (21,21); hexagon body (66,128) -> (46,90).
	for _, p := range [][2]int{{21, 21}, {158, 21}, {21, 158}, {158, 158}} {
		if got := rgba(p[0], p[1]); !near(got, azulBox, 3) {
			t.Errorf("plate inner corner (%d,%d) = %+v, want ~#0F1F3A", p[0], p[1], got)
		}
	}
	if got := rgba(46, 90); !near(got, branco, 3) {
		t.Errorf("hexagon body = %+v, want ~#FFFFFF", got)
	}
}

func TestGeneratingTwiceYieldsTheSameBytes(t *testing.T) {
	primary, plate := primaryIconSource(t), plateIconSource(t)
	a, err := iconres.BuildWebIcons(primary, plate)
	if err != nil {
		t.Fatalf("BuildWebIcons: %v", err)
	}
	b, err := iconres.BuildWebIcons(primary, plate)
	if err != nil {
		t.Fatalf("BuildWebIcons: %v", err)
	}
	if !bytes.Equal(a.FaviconICO, b.FaviconICO) || !bytes.Equal(a.AppleTouchPNG, b.AppleTouchPNG) {
		t.Error("web icons differ between two generations")
	}
	meta := iconres.VersionMetadata{Version: "1.2.3", ProductName: "Cockpit Digital"}
	s1, err := iconres.BuildWindowsAMD64Syso(primary, meta)
	if err != nil {
		t.Fatalf("BuildWindowsAMD64Syso: %v", err)
	}
	s2, _ := iconres.BuildWindowsAMD64Syso(primary, meta)
	if !bytes.Equal(s1, s2) {
		t.Error(".syso differs between two generations")
	}
}

func TestLandingPageFaviconsAreByteForByteTheWebAppFavicons(t *testing.T) {
	icons, err := iconres.BuildWebIcons(primaryIconSource(t), plateIconSource(t))
	if err != nil {
		t.Fatalf("BuildWebIcons: %v", err)
	}
	for _, f := range icons.Files() {
		if !bytes.Equal(readRepoFile(t, "site", f.Name), readRepoFile(t, "web", "public", f.Name)) {
			t.Errorf("site/%s differs from web/public/%s: run go run ./tools/genicon", f.Name, f.Name)
		}
	}
}

func TestLandingPageBrandSymbolIsTheKitSmallReversedSymbol(t *testing.T) {
	kit := readRepoFile(t, "docs", "logo", "kit", "master", "cockpit-symbol-small-reversed.svg")
	if !bytes.Equal(readRepoFile(t, "site", "img", "cockpit-symbol-reversed.svg"), kit) {
		t.Error("site/img/cockpit-symbol-reversed.svg is not byte-for-byte docs/logo/kit/master/cockpit-symbol-small-reversed.svg")
	}
}

package iconres_test

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/ebdonato/cockpit-board/internal/iconres"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	return filepath.Clean(filepath.Join(wd, "..", ".."))
}

func TestBuildICOAndPNGFromSingleSVGSource(t *testing.T) {
	root := repoRoot(t)
	svgBytes, err := os.ReadFile(filepath.Join(root, "assets", "icon", "cockpit-icon.svg"))
	if err != nil {
		t.Fatalf("read cockpit-icon.svg: %v", err)
	}

	icoBytes, err := iconres.BuildICOFromSVG(svgBytes, []int{16, 32, 48, 256})
	if err != nil {
		t.Fatalf("BuildICOFromSVG: %v", err)
	}

	// Verify ICO header: reserved=0, type=1, count=4.
	if len(icoBytes) < 6+4*16 {
		t.Fatalf("ICO too short: %d bytes", len(icoBytes))
	}
	reserved := binary.LittleEndian.Uint16(icoBytes[0:2])
	typ := binary.LittleEndian.Uint16(icoBytes[2:4])
	count := binary.LittleEndian.Uint16(icoBytes[4:6])
	if reserved != 0 || typ != 1 || count != 4 {
		t.Fatalf("unexpected ICO header: reserved=%d type=%d count=%d", reserved, typ, count)
	}

	expectedSizes := []byte{16, 32, 48, 0} // 0 encodes 256 in ICO format
	for i, want := range expectedSizes {
		entry := icoBytes[6+i*16 : 6+(i+1)*16]
		if entry[0] != want || entry[1] != want {
			t.Errorf("ICO entry %d dimensions = %dx%d, want %dx%d", i, entry[0], entry[1], want, want)
		}
		size := binary.LittleEndian.Uint32(entry[8:12])
		offset := binary.LittleEndian.Uint32(entry[12:16])
		if int(offset+size) > len(icoBytes) || size == 0 {
			t.Errorf("ICO entry %d invalid bounds offset=%d size=%d total=%d", i, offset, size, len(icoBytes))
		}
	}

	// Verify PNG generation for apple-touch-icon.
	const appleSize = iconres.AppleTouchIconSize
	pngBytes, err := iconres.BuildPNGFromSVG(svgBytes, appleSize)
	if err != nil {
		t.Fatalf("BuildPNGFromSVG: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("decode generated PNG: %v", err)
	}
	if img.Bounds().Dx() != appleSize || img.Bounds().Dy() != appleSize {
		t.Fatalf("PNG size = %dx%d, want %dx%d", img.Bounds().Dx(), img.Bounds().Dy(), appleSize, appleSize)
	}
	// Ensure non-blank artwork: the hexagon body left of the grid (256-unit x=30,y=128)
	// must not be transparent. The center itself is the grid's open crossbar.
	_, _, _, a := img.At(21, 90).RGBA()
	if a == 0 {
		t.Fatalf("hexagon body pixel of rasterized icon is unexpectedly transparent")
	}
}

func TestBuildWindowsSysoAndEmbedInPEExecutable(t *testing.T) {
	root := repoRoot(t)
	svgBytes, err := os.ReadFile(filepath.Join(root, "assets", "icon", "cockpit-icon.svg"))
	if err != nil {
		t.Fatalf("read cockpit-icon.svg: %v", err)
	}

	sysoBytes, err := iconres.BuildWindowsAMD64Syso(svgBytes, iconres.VersionMetadata{
		Version:          "1.2.3",
		ProductName:      "Cockpit Digital",
		FileDescription:  "Cockpit Digital — Modo Fórmula 1",
		CompanyName:      "Cockpit Digital",
		OriginalFilename: "cockpit.exe",
		InternalName:     "cockpit",
	})
	if err != nil {
		t.Fatalf("BuildWindowsAMD64Syso: %v", err)
	}

	// Check COFF header machine == AMD64 (0x8664) and 1 section (.rsrc).
	if len(sysoBytes) < 60 {
		t.Fatalf("syso too short: %d", len(sysoBytes))
	}
	machine := binary.LittleEndian.Uint16(sysoBytes[0:2])
	numSec := binary.LittleEndian.Uint16(sysoBytes[2:4])
	if machine != 0x8664 || numSec != 1 {
		t.Fatalf("unexpected COFF header: machine=0x%x sections=%d", machine, numSec)
	}

	// Verify the checked-in cmd/cockpit/rsrc_windows_amd64.syso links cleanly into a real
	// CGO_ENABLED=0 Windows PE executable containing RT_ICON, RT_GROUP_ICON, and RT_VERSION!
	outExe := filepath.Join(t.TempDir(), "cockpit.exe")
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags", "-s -w -X main.version=0.1.0", "-o", outExe, "./cmd/cockpit")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cross-build windows/amd64 failed: %v\n%s", err, string(out))
	}

	peFile, err := pe.Open(outExe)
	if err != nil {
		t.Fatalf("pe.Open(%s): %v", outExe, err)
	}
	defer peFile.Close()

	rsrc := peFile.Section(".rsrc")
	if rsrc == nil {
		t.Fatalf("compiled cockpit.exe has no .rsrc section")
	}
	rsrcData, err := rsrc.Data()
	if err != nil {
		t.Fatalf("read .rsrc data: %v", err)
	}

	types := parsePEResourceTypes(t, rsrcData)
	if types[3] < 4 {
		t.Errorf("expected >= 4 RT_ICON (type 3) entries in PE .rsrc, got %d", types[3])
	}
	if types[14] < 1 {
		t.Errorf("expected >= 1 RT_GROUP_ICON (type 14) entry in PE .rsrc, got %d", types[14])
	}
	if types[16] < 1 {
		t.Errorf("expected >= 1 RT_VERSION (type 16) entry in PE .rsrc, got %d", types[16])
	}

	// Verify UTF-16LE version metadata strings appear in .rsrc.
	for _, want := range []string{"Cockpit Digital", "cockpit.exe", "VS_VERSION_INFO"} {
		if !bytes.Contains(rsrcData, encodeUTF16LE(want)) {
			t.Errorf("expected UTF-16LE string %q in PE .rsrc version info", want)
		}
	}
}

func TestWebPublicIconsMatchSingleSourceSVG(t *testing.T) {
	root := repoRoot(t)
	srcSVG, err := os.ReadFile(filepath.Join(root, "assets", "icon", "cockpit-icon.svg"))
	if err != nil {
		t.Fatalf("read source SVG: %v", err)
	}
	pubSVG, err := os.ReadFile(filepath.Join(root, "web", "public", "favicon.svg"))
	if err != nil {
		t.Fatalf("read web/public/favicon.svg: %v", err)
	}
	if !bytes.Equal(bytes.TrimSpace(srcSVG), bytes.TrimSpace(pubSVG)) {
		t.Fatalf("web/public/favicon.svg does not match assets/icon/cockpit-icon.svg")
	}
	icoBytes, err := os.ReadFile(filepath.Join(root, "web", "public", "favicon.ico"))
	if err != nil {
		t.Fatalf("read web/public/favicon.ico: %v", err)
	}
	if len(icoBytes) < 6 || binary.LittleEndian.Uint16(icoBytes[2:4]) != 1 {
		t.Fatalf("web/public/favicon.ico is not a valid ICO file")
	}
	if !strings.Contains(string(srcSVG), "<svg") {
		t.Fatalf("source SVG invalid")
	}
}

// parsePEResourceTypes counts level-2 entries per level-1 numeric resource type in a PE .rsrc section.
func parsePEResourceTypes(t *testing.T, data []byte) map[uint32]int {
	t.Helper()
	if len(data) < 16 {
		t.Fatalf(".rsrc too small: %d", len(data))
	}
	numNamed := int(binary.LittleEndian.Uint16(data[12:14]))
	numID := int(binary.LittleEndian.Uint16(data[14:16]))
	out := make(map[uint32]int)
	off := 16
	for i := 0; i < numNamed+numID; i++ {
		if off+8 > len(data) {
			break
		}
		nameOrID := binary.LittleEndian.Uint32(data[off : off+4])
		offsetToData := binary.LittleEndian.Uint32(data[off+4 : off+8])
		off += 8
		if nameOrID&0x80000000 != 0 || offsetToData&0x80000000 == 0 {
			continue
		}
		subOff := int(offsetToData & 0x7fffffff)
		if subOff+16 > len(data) {
			continue
		}
		subNamed := int(binary.LittleEndian.Uint16(data[subOff+12 : subOff+14]))
		subID := int(binary.LittleEndian.Uint16(data[subOff+14 : subOff+16]))
		out[nameOrID] = subNamed + subID
	}
	return out
}

func encodeUTF16LE(s string) []byte {
	u := utf16.Encode([]rune(s))
	buf := make([]byte, len(u)*2)
	for i, r := range u {
		binary.LittleEndian.PutUint16(buf[i*2:], r)
	}
	return buf
}

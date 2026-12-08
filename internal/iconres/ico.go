package iconres

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
)

// DefaultIconSizes are the standard multi-resolution Windows & browser icon dimensions.
var DefaultIconSizes = []int{16, 32, 48, 256}

type iconImageEntry struct {
	Size int
	Data []byte
}

// BuildPNGFromSVG rasterizes the SVG source into a PNG of size x size pixels.
func BuildPNGFromSVG(svgBytes []byte, size int) ([]byte, error) {
	img, err := RenderSVGToRGBA(svgBytes, size)
	if err != nil {
		return nil, err
	}
	return encodePNG(img)
}

// BuildICOFromSVG builds a multi-resolution Windows/browser .ico file from the single SVG source.
// Icons <= 48px use 32-bit BGRA BMP DIBs (universal Win32/browser compatibility) and >= 64px use PNG.
func BuildICOFromSVG(svgBytes []byte, sizes []int) ([]byte, error) {
	entries, err := buildIconEntries(svgBytes, sizes)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	// ICONDIR header (6 bytes)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))            // idReserved
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))            // idType (1 = ICO)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(entries))) // idCount

	offset := uint32(6 + len(entries)*16)
	for _, e := range entries {
		dim := uint8(e.Size)
		if e.Size >= 256 {
			dim = 0
		}
		buf.WriteByte(dim)                                           // bWidth
		buf.WriteByte(dim)                                           // bHeight
		buf.WriteByte(0)                                             // bColorCount
		buf.WriteByte(0)                                             // bReserved
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1))       // wPlanes
		_ = binary.Write(&buf, binary.LittleEndian, uint16(32))      // wBitCount
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(e.Data)))
		_ = binary.Write(&buf, binary.LittleEndian, offset)
		offset += uint32(len(e.Data))
	}
	for _, e := range entries {
		buf.Write(e.Data)
	}
	return buf.Bytes(), nil
}

func buildIconEntries(svgBytes []byte, sizes []int) ([]iconImageEntry, error) {
	if len(sizes) == 0 {
		sizes = DefaultIconSizes
	}
	entries := make([]iconImageEntry, 0, len(sizes))
	for _, sz := range sizes {
		if sz <= 0 || sz > 256 {
			return nil, fmt.Errorf("icon size %d out of supported range [1..256]", sz)
		}
		img, err := RenderSVGToRGBA(svgBytes, sz)
		if err != nil {
			return nil, err
		}
		var payload []byte
		if sz <= 48 {
			payload = encodeIconDIB(img)
		} else {
			payload, err = encodePNG(img)
			if err != nil {
				return nil, err
			}
		}
		entries = append(entries, iconImageEntry{Size: sz, Data: payload})
	}
	return entries, nil
}

func encodePNG(img *image.RGBA) ([]byte, error) {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// encodeIconDIB encodes an RGBA image as a 32-bit BGRA BITMAPINFOHEADER DIB + 1-bit AND mask.
func encodeIconDIB(img *image.RGBA) []byte {
	w := img.Bounds().Dx()
	h := img.Bounds().Dy()
	andRowBytes := ((w + 31) / 32) * 4
	xorBytes := w * h * 4
	andBytes := andRowBytes * h

	var buf bytes.Buffer
	buf.Grow(40 + xorBytes + andBytes)

	// BITMAPINFOHEADER (40 bytes)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(40))          // biSize
	_ = binary.Write(&buf, binary.LittleEndian, int32(w))            // biWidth
	_ = binary.Write(&buf, binary.LittleEndian, int32(h*2))          // biHeight (XOR + AND)
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))           // biPlanes
	_ = binary.Write(&buf, binary.LittleEndian, uint16(32))          // biBitCount
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))           // biCompression (BI_RGB)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(xorBytes+andBytes))
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))            // biXPelsPerMeter
	_ = binary.Write(&buf, binary.LittleEndian, int32(0))            // biYPelsPerMeter
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))           // biClrUsed
	_ = binary.Write(&buf, binary.LittleEndian, uint32(0))           // biClrImportant

	// Bottom-up 32-bit BGRA XOR bitmap (un-premultiplied for Windows ICO convention)
	for y := h - 1; y >= 0; y-- {
		for x := 0; x < w; x++ {
			c := img.RGBAAt(x, y)
			r, g, b, a := c.R, c.G, c.B, c.A
			if a > 0 && a < 255 {
				r = uint8(min(255, int(r)*255/int(a)))
				g = uint8(min(255, int(g)*255/int(a)))
				b = uint8(min(255, int(b)*255/int(a)))
			}
			buf.WriteByte(b)
			buf.WriteByte(g)
			buf.WriteByte(r)
			buf.WriteByte(a)
		}
	}

	// Bottom-up 1-bit AND mask (1 = transparent, 0 = opaque)
	row := make([]byte, andRowBytes)
	for y := h - 1; y >= 0; y-- {
		for i := range row {
			row[i] = 0
		}
		for x := 0; x < w; x++ {
			if img.RGBAAt(x, y).A == 0 {
				row[x/8] |= 1 << uint(7-(x%8))
			}
		}
		buf.Write(row)
	}

	return buf.Bytes()
}

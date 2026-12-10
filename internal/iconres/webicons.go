package iconres

import "fmt"

// AppleTouchIconSize is the edge, in pixels, of web/public/apple-touch-icon.png.
const AppleTouchIconSize = 180

// WebIcons holds the icon files served from web/public.
type WebIcons struct {
	FaviconSVG    []byte // byte-for-byte copy of the primary icon source
	FaviconICO    []byte // primary icon at DefaultIconSizes
	AppleTouchPNG []byte // plate icon at AppleTouchIconSize
}

// BuildWebIcons builds the web favicons from the two icon sources: the primary icon
// (favicon.svg, favicon.ico) and the plate icon (apple-touch-icon.png).
func BuildWebIcons(primarySVG, plateSVG []byte) (WebIcons, error) {
	ico, err := BuildICOFromSVG(primarySVG, DefaultIconSizes)
	if err != nil {
		return WebIcons{}, fmt.Errorf("favicon.ico: %w", err)
	}
	apple, err := BuildPNGFromSVG(plateSVG, AppleTouchIconSize)
	if err != nil {
		return WebIcons{}, fmt.Errorf("apple-touch-icon.png: %w", err)
	}
	svg := make([]byte, len(primarySVG))
	copy(svg, primarySVG)
	return WebIcons{FaviconSVG: svg, FaviconICO: ico, AppleTouchPNG: apple}, nil
}

// WebIconFile is one favicon file: the name it is written and served under, and its bytes.
type WebIconFile struct {
	Name string
	Data []byte
}

// Files lists the favicon files in a fixed order. Every copy of the favicons
// (web/public and site) holds exactly these files.
func (w WebIcons) Files() []WebIconFile {
	return []WebIconFile{
		{Name: "favicon.svg", Data: w.FaviconSVG},
		{Name: "favicon.ico", Data: w.FaviconICO},
		{Name: "apple-touch-icon.png", Data: w.AppleTouchPNG},
	}
}

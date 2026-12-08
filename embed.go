package cockpit

import "embed"

// SchemasFS embeds the canonical JSON Schema Draft 2020-12 contracts.
//
//go:embed schemas/v1/*.schema.json
var SchemasFS embed.FS

// DefaultTrackJSON embeds the official default Interlagos track definition.
//
//go:embed tracks/interlagos.track.json
var DefaultTrackJSON []byte

// WebDistFS embeds the compiled MPA frontend bundle (with a versioned placeholder
// so Go tests compile on a clean checkout before the frontend build).
//
//go:embed web/dist
var WebDistFS embed.FS

// WebIconsFS embeds the generated shared favicon assets (favicon.svg, favicon.ico,
// apple-touch-icon.png) so they are always served even before the Vite build.
//
//go:embed web/public/favicon.svg web/public/favicon.ico web/public/apple-touch-icon.png
var WebIconsFS embed.FS

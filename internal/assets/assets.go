package assets

import (
	"io/fs"

	cockpit "github.com/ebdonato/cockpit-board"
)

// SchemasV1FS returns a filesystem rooted at schemas/v1/.
func SchemasV1FS() fs.FS {
	sub, err := fs.Sub(cockpit.SchemasFS, "schemas/v1")
	if err != nil {
		panic("embedded schemas/v1 missing: " + err.Error())
	}
	return sub
}

// DefaultTrackJSON returns a copy of the embedded default track JSON bytes.
func DefaultTrackJSON() []byte {
	out := make([]byte, len(cockpit.DefaultTrackJSON))
	copy(out, cockpit.DefaultTrackJSON)
	return out
}

// WebDistFS returns a filesystem rooted at web/dist/.
func WebDistFS() fs.FS {
	sub, err := fs.Sub(cockpit.WebDistFS, "web/dist")
	if err != nil {
		panic("embedded web/dist missing: " + err.Error())
	}
	return sub
}

// WebIconsFS returns a filesystem rooted at web/public/ containing the shared icon files.
func WebIconsFS() fs.FS {
	sub, err := fs.Sub(cockpit.WebIconsFS, "web/public")
	if err != nil {
		panic("embedded web/public icons missing: " + err.Error())
	}
	return sub
}

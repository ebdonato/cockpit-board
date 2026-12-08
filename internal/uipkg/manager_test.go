package uipkg_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ebdonato/cockpit-board/internal/uipkg"
)

func writePackFile(t *testing.T, baseDir, relPath, content string) string {
	t.Helper()
	full := filepath.Join(baseDir, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
	return full
}

func strPtr(s string) *string { return &s }

func TestDiscoverMissingDirDoesNotCreateIt(t *testing.T) {
	missingDir := filepath.Join(t.TempDir(), "uis")
	mgr := uipkg.NewManager(missingDir)
	mgr.Discover()

	if _, err := os.Stat(missingDir); !os.IsNotExist(err) {
		t.Fatalf("NewManager/Discover must NEVER create missing uis/ directory, stat err=%v", err)
	}
	packs, invalid := mgr.List()
	if len(packs) != 0 || len(invalid) != 0 {
		t.Fatalf("expected empty catalog on missing dir, got packs=%d invalid=%d", len(packs), len(invalid))
	}
	slots := mgr.ActiveSlots()
	if slots.Board != uipkg.OfficialID || slots.Controller != uipkg.OfficialID {
		t.Fatalf("expected official defaults, got %+v", slots)
	}
}

func TestDiscoverValidAndInvalidPacksWithPTBRDiagnostics(t *testing.T) {
	uisDir := filepath.Join(t.TempDir(), "uis")

	// 1. Valid board-only pack
	writePackFile(t, uisDir, "retro-tv/ui.json", `{
		"schemaVersion": 1,
		"id": "retro-tv",
		"name": "Mesa Retrô TV",
		"version": "1.0.0",
		"protocolVersion": 1,
		"author": "Comunidade",
		"slots": { "board": { "entry": "board/index.html" } }
	}`)
	writePackFile(t, uisDir, "retro-tv/board/index.html", "<!doctype html><h1>Retro TV</h1>")
	writePackFile(t, uisDir, "retro-tv/board/style.css", "body{background:#000}")

	// 2. Valid controller-only pack
	writePackFile(t, uisDir, "mini-pad/ui.json", `{
		"schemaVersion": 1,
		"id": "mini-pad",
		"name": "Painel Minimalista",
		"version": "2.1.0",
		"protocolVersion": 1,
		"slots": { "controller": { "entry": "play.html" } }
	}`)
	writePackFile(t, uisDir, "mini-pad/play.html", "<!doctype html><h1>Mini Pad</h1>")

	// 3. Invalid: missing ui.json
	if err := os.MkdirAll(filepath.Join(uisDir, "no-manifest"), 0o755); err != nil {
		t.Fatalf("mkdir no-manifest: %v", err)
	}

	// 4. Invalid: schema violation (host slot forbidden)
	writePackFile(t, uisDir, "bad-schema/ui.json", `{
		"schemaVersion": 1,
		"id": "bad-schema",
		"name": "Inválido",
		"version": "1.0.0",
		"protocolVersion": 1,
		"slots": { "host": { "entry": "host.html" } }
	}`)

	// 5. Invalid: declared entry file does not exist
	writePackFile(t, uisDir, "missing-entry/ui.json", `{
		"schemaVersion": 1,
		"id": "missing-entry",
		"name": "Sem HTML",
		"version": "1.0.0",
		"protocolVersion": 1,
		"slots": { "board": { "entry": "index.html" } }
	}`)

	// 6. Invalid: duplicate id colliding with retro-tv
	writePackFile(t, uisDir, "z-duplicate/ui.json", `{
		"schemaVersion": 1,
		"id": "retro-tv",
		"name": "Duplicado",
		"version": "1.0.0",
		"protocolVersion": 1,
		"slots": { "board": { "entry": "index.html" } }
	}`)
	writePackFile(t, uisDir, "z-duplicate/index.html", "<!doctype html><h1>Dup</h1>")

	mgr := uipkg.NewManager(uisDir)
	mgr.Discover()

	packs, invalid := mgr.List()
	if len(packs) != 2 {
		t.Fatalf("expected 2 valid packs, got %d (%+v)", len(packs), packs)
	}
	if len(invalid) != 4 {
		t.Fatalf("expected 4 invalid pack diagnostics, got %d (%+v)", len(invalid), invalid)
	}
	for _, diag := range invalid {
		if diag.Slug == "" || len(diag.Errors) == 0 || diag.Errors[0].Code == "" || diag.Errors[0].Message == "" {
			t.Fatalf("diagnostic must have slug, code, and PT-BR message: %+v", diag)
		}
	}

	// Independent slot selection: board -> retro-tv, controller stays official
	slots, err := mgr.Select(strPtr("retro-tv"), nil)
	if err != nil {
		t.Fatalf("select retro-tv board: %v", err)
	}
	if slots.Board != "retro-tv" || slots.Controller != uipkg.OfficialID {
		t.Fatalf("unexpected slots after board select: %+v", slots)
	}

	// Reject assigning board-only pack to controller slot
	if _, err := mgr.Select(nil, strPtr("retro-tv")); !errors.Is(err, uipkg.ErrSlotNotSupported) {
		t.Fatalf("expected ErrSlotNotSupported assigning board-only pack to controller, got: %v", err)
	}

	// Independent controller selection: controller -> mini-pad, board stays retro-tv
	slots, err = mgr.Select(nil, strPtr("mini-pad"))
	if err != nil {
		t.Fatalf("select mini-pad controller: %v", err)
	}
	if slots.Board != "retro-tv" || slots.Controller != "mini-pad" {
		t.Fatalf("unexpected slots after controller select: %+v", slots)
	}

	// Resolve entry files cleanly
	boardEntry, pid, ok := mgr.ResolveSlotEntry(uipkg.SlotBoard)
	if !ok || pid != "retro-tv" || filepath.Base(boardEntry) != "index.html" {
		t.Fatalf("unexpected board entry resolution: path=%q pid=%q ok=%v", boardEntry, pid, ok)
	}
	ctrlEntry, pid, ok := mgr.ResolveSlotEntry(uipkg.SlotController)
	if !ok || pid != "mini-pad" || filepath.Base(ctrlEntry) != "play.html" {
		t.Fatalf("unexpected controller entry resolution: path=%q pid=%q ok=%v", ctrlEntry, pid, ok)
	}

	// Deleting active pack (and its duplicate folder) and re-discovering safely falls back to official!
	if err := os.RemoveAll(filepath.Join(uisDir, "retro-tv")); err != nil {
		t.Fatalf("remove retro-tv: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(uisDir, "z-duplicate")); err != nil {
		t.Fatalf("remove z-duplicate: %v", err)
	}
	mgr.Discover()
	slots = mgr.ActiveSlots()
	if slots.Board != uipkg.OfficialID || slots.Controller != "mini-pad" {
		t.Fatalf("expected board fallback to official while keeping mini-pad, got %+v", slots)
	}
}

func TestConfinementBlocksTraversalAndSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	uisDir := filepath.Join(root, "uis")
	secretFile := writePackFile(t, root, "secret.txt", "TOP_SECRET")

	writePackFile(t, uisDir, "safe-pack/ui.json", `{
		"schemaVersion": 1,
		"id": "safe-pack",
		"name": "Pacote Seguro",
		"version": "1.0.0",
		"protocolVersion": 1,
		"slots": { "board": { "entry": "index.html" } }
	}`)
	writePackFile(t, uisDir, "safe-pack/index.html", "<!doctype html><h1>Safe</h1>")
	writePackFile(t, uisDir, "safe-pack/assets/app.js", "console.log('ok');")

	mgr := uipkg.NewManager(uisDir)
	mgr.Discover()

	// Valid confined file
	resolved, err := mgr.ResolvePackFile("safe-pack", "assets/app.js")
	if err != nil {
		t.Fatalf("expected valid confined file to resolve, got: %v", err)
	}
	if filepath.Base(resolved) != "app.js" {
		t.Fatalf("unexpected resolved path: %s", resolved)
	}

	// Path traversal vectors MUST be blocked with ErrPathTraversal
	traversalVectors := []string{
		"../secret.txt",
		"../../secret.txt",
		"assets/../../secret.txt",
		`..\secret.txt`,
		`assets\..\..\secret.txt`,
		"/etc/passwd",
		"assets/app.js\x00.png",
		"..",
		".",
		"",
	}
	for _, vec := range traversalVectors {
		if _, err := mgr.ResolvePackFile("safe-pack", vec); !errors.Is(err, uipkg.ErrPathTraversal) {
			t.Errorf("vector %q: expected ErrPathTraversal, got %v", vec, err)
		}
	}

	// Directory path must not be served as a file
	if _, err := mgr.ResolvePackFile("safe-pack", "assets"); err == nil {
		t.Errorf("expected error when resolving directory path")
	}

	// Symlink escape test (when OS allows creating symlinks)
	linkPath := filepath.Join(uisDir, "safe-pack", "escape.txt")
	if err := os.Symlink(secretFile, linkPath); err == nil {
		if _, err := mgr.ResolvePackFile("safe-pack", "escape.txt"); !errors.Is(err, uipkg.ErrPathTraversal) {
			t.Fatalf("symlink outside pack directory MUST be blocked with ErrPathTraversal, got: %v", err)
		}
	} else {
		t.Logf("skipping symlink creation check on this OS/privilege level: %v", err)
	}
}

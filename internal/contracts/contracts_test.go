package contracts_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ebdonato/cockpit-board/internal/assets"
	"github.com/ebdonato/cockpit-board/internal/contracts"
)

func TestTrackSchemaFixturesAndEmbeddedInterlagos(t *testing.T) {
	v, err := contracts.NewValidator()
	if err != nil {
		t.Fatalf("NewValidator() failed: %v", err)
	}

	if err := v.ValidateTrack(assets.DefaultTrackJSON()); err != nil {
		t.Fatalf("embedded interlagos.track.json should be valid: %v", err)
	}

	validDir := filepath.Join("..", "..", "testdata", "contracts", "track", "valid")
	validFiles, err := os.ReadDir(validDir)
	if err != nil {
		t.Fatalf("read valid track fixtures: %v", err)
	}
	if len(validFiles) == 0 {
		t.Fatal("expected at least one valid track fixture")
	}
	for _, f := range validFiles {
		t.Run("valid/"+f.Name(), func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(validDir, f.Name()))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			if err := v.ValidateTrack(data); err != nil {
				t.Errorf("expected valid track fixture %s to pass, got: %v", f.Name(), err)
			}
		})
	}

	invalidDir := filepath.Join("..", "..", "testdata", "contracts", "track", "invalid")
	invalidFiles, err := os.ReadDir(invalidDir)
	if err != nil {
		t.Fatalf("read invalid track fixtures: %v", err)
	}
	if len(invalidFiles) == 0 {
		t.Fatal("expected at least one invalid track fixture")
	}
	for _, f := range invalidFiles {
		t.Run("invalid/"+f.Name(), func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(invalidDir, f.Name()))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			if err := v.ValidateTrack(data); err == nil {
				t.Errorf("expected invalid track fixture %s to fail validation", f.Name())
			}
		})
	}
}

func TestProtocolSchemaFixtures(t *testing.T) {
	v, err := contracts.NewValidator()
	if err != nil {
		t.Fatalf("NewValidator() failed: %v", err)
	}

	defNameFromFile := func(filename string) string {
		base := strings.TrimSuffix(filename, ".json")
		if idx := strings.IndexByte(base, '-'); idx > 0 {
			return base[:idx]
		}
		return base
	}

	validDir := filepath.Join("..", "..", "testdata", "contracts", "protocol", "valid")
	validFiles, err := os.ReadDir(validDir)
	if err != nil {
		t.Fatalf("read valid protocol fixtures: %v", err)
	}
	if len(validFiles) == 0 {
		t.Fatal("expected at least one valid protocol fixture")
	}
	for _, f := range validFiles {
		def := defNameFromFile(f.Name())
		t.Run("valid/"+f.Name(), func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(validDir, f.Name()))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			if err := v.ValidateProtocolDef(def, data); err != nil {
				t.Errorf("expected valid protocol fixture %s (#/$defs/%s) to pass, got: %v", f.Name(), def, err)
			}
		})
	}

	invalidDir := filepath.Join("..", "..", "testdata", "contracts", "protocol", "invalid")
	invalidFiles, err := os.ReadDir(invalidDir)
	if err != nil {
		t.Fatalf("read invalid protocol fixtures: %v", err)
	}
	if len(invalidFiles) == 0 {
		t.Fatal("expected at least one invalid protocol fixture")
	}
	for _, f := range invalidFiles {
		def := defNameFromFile(f.Name())
		t.Run("invalid/"+f.Name(), func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(invalidDir, f.Name()))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			if err := v.ValidateProtocolDef(def, data); err == nil {
				t.Errorf("expected invalid protocol fixture %s (#/$defs/%s) to fail validation", f.Name(), def)
			}
		})
	}
}

func TestUIManifestSchemaFixtures(t *testing.T) {
	v, err := contracts.NewValidator()
	if err != nil {
		t.Fatalf("NewValidator() failed: %v", err)
	}

	validDir := filepath.Join("..", "..", "testdata", "contracts", "ui", "valid")
	validFiles, err := os.ReadDir(validDir)
	if err != nil {
		t.Fatalf("read valid ui fixtures: %v", err)
	}
	if len(validFiles) == 0 {
		t.Fatal("expected at least one valid ui fixture")
	}
	for _, f := range validFiles {
		t.Run("valid/"+f.Name(), func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(validDir, f.Name()))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			if err := v.ValidateUIManifest(data); err != nil {
				t.Errorf("expected valid ui fixture %s to pass, got: %v", f.Name(), err)
			}
		})
	}

	invalidDir := filepath.Join("..", "..", "testdata", "contracts", "ui", "invalid")
	invalidFiles, err := os.ReadDir(invalidDir)
	if err != nil {
		t.Fatalf("read invalid ui fixtures: %v", err)
	}
	if len(invalidFiles) == 0 {
		t.Fatal("expected at least one invalid ui fixture")
	}
	for _, f := range invalidFiles {
		t.Run("invalid/"+f.Name(), func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(invalidDir, f.Name()))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			if err := v.ValidateUIManifest(data); err == nil {
				t.Errorf("expected invalid ui fixture %s to fail validation", f.Name())
			}
		})
	}
}

func TestAllFourCanonicalSchemasEmbeddedAndCompiled(t *testing.T) {
	schemasFS := assets.SchemasV1FS()
	for _, name := range []string{
		"track.schema.json",
		"protocol.schema.json",
		"ui.schema.json",
		"save.schema.json",
	} {
		data, err := os.ReadFile(filepath.Join("..", "..", "schemas", "v1", name))
		if err != nil {
			t.Fatalf("schema file schemas/v1/%s missing: %v", name, err)
		}
		if len(data) == 0 {
			t.Fatalf("schema file schemas/v1/%s is empty", name)
		}
		f, err := schemasFS.Open(name)
		if err != nil {
			t.Fatalf("embedded schema %s missing: %v", name, err)
		}
		_ = f.Close()
	}

	if _, err := contracts.NewValidator(); err != nil {
		t.Fatalf("NewValidator() must compile all 4 canonical schemas cleanly: %v", err)
	}
}

func TestSaveSchemaFixtures(t *testing.T) {
	v, err := contracts.NewValidator()
	if err != nil {
		t.Fatalf("NewValidator() failed: %v", err)
	}

	validDir := filepath.Join("..", "..", "testdata", "contracts", "save", "valid")
	validFiles, err := os.ReadDir(validDir)
	if err != nil {
		t.Fatalf("read valid save fixtures: %v", err)
	}
	if len(validFiles) == 0 {
		t.Fatal("expected at least one valid save fixture")
	}
	for _, f := range validFiles {
		t.Run("valid/"+f.Name(), func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(validDir, f.Name()))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			if err := v.ValidateSave(data); err != nil {
				t.Errorf("expected valid save fixture %s to pass, got: %v", f.Name(), err)
			}
		})
	}

	invalidDir := filepath.Join("..", "..", "testdata", "contracts", "save", "invalid")
	invalidFiles, err := os.ReadDir(invalidDir)
	if err != nil {
		t.Fatalf("read invalid save fixtures: %v", err)
	}
	if len(invalidFiles) == 0 {
		t.Fatal("expected at least one invalid save fixture")
	}
	for _, f := range invalidFiles {
		t.Run("invalid/"+f.Name(), func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(invalidDir, f.Name()))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			if err := v.ValidateSave(data); err == nil {
				t.Errorf("expected invalid save fixture %s to fail validation", f.Name())
			}
		})
	}
}

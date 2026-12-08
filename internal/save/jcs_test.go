package save_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/ebdonato/cockpit-board/internal/save"
)

type jcsVector struct {
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	Canonical string          `json:"canonical"`
	SHA256    string          `json:"sha256"`
}

func TestCanonicalJSONAndSHA256Vectors(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "contracts", "save", "jcs-vectors.json"))
	if err != nil {
		t.Fatalf("read jcs-vectors.json: %v", err)
	}
	var vectors []jcsVector
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatalf("parse jcs-vectors.json: %v", err)
	}
	if len(vectors) < 5 {
		t.Fatalf("expected at least 5 JCS vectors, got %d", len(vectors))
	}

	for _, tc := range vectors {
		t.Run(tc.Name, func(t *testing.T) {
			canon, err := save.CanonicalizeJSON(tc.Input)
			if err != nil {
				t.Fatalf("CanonicalizeJSON failed: %v", err)
			}
			if string(canon) != tc.Canonical {
				t.Fatalf("canonical mismatch:\n got: %s\nwant: %s", string(canon), tc.Canonical)
			}
			sum := sha256.Sum256(canon)
			gotHex := hex.EncodeToString(sum[:])
			if gotHex != tc.SHA256 {
				t.Fatalf("sha256 mismatch:\n got: %s\nwant: %s", gotHex, tc.SHA256)
			}
		})
	}
}

func TestSaveIntegrityDigestIgnoresIntegrityFieldAndWhitespaceReformatting(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "contracts", "save", "valid", "racing-no-integrity.save.json"))
	if err != nil {
		t.Fatalf("read save fixture: %v", err)
	}

	digestOriginal, err := save.ComputeIntegrityDigest(raw)
	if err != nil {
		t.Fatalf("ComputeIntegrityDigest(original) failed: %v", err)
	}
	if len(digestOriginal) != 64 {
		t.Fatalf("expected 64-char sha256 hex digest, got %q", digestOriginal)
	}

	const wantCrossLanguageDigest = "fb4797061b2042e2ac7dd645fa6b5c78804f9027699166f22943f18fc875a11e"
	if digestOriginal != wantCrossLanguageDigest {
		t.Fatalf("cross-language Go/TS save digest mismatch:\n got: %s\nwant: %s", digestOriginal, wantCrossLanguageDigest)
	}

	// Reformat with heavy indentation, extra whitespace, and an embedded integrity block.
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	obj["integrity"] = map[string]any{
		"algorithm": "sha256",
		"digest":    digestOriginal,
	}
	reformatted, err := json.MarshalIndent(obj, "", "    ")
	if err != nil {
		t.Fatalf("marshal indent: %v", err)
	}

	digestReformatted, err := save.ComputeIntegrityDigest(reformatted)
	if err != nil {
		t.Fatalf("ComputeIntegrityDigest(reformatted) failed: %v", err)
	}
	if digestReformatted != digestOriginal {
		t.Fatalf("reformatting/adding integrity altered digest: got %s, want %s", digestReformatted, digestOriginal)
	}
}

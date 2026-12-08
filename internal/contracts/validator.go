package contracts

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/ebdonato/cockpit-board/internal/assets"
)

const (
	trackSchemaURL    = "https://cockpit-digital.local/schemas/v1/track.schema.json"
	protocolSchemaURL = "https://cockpit-digital.local/schemas/v1/protocol.schema.json"
	uiSchemaURL       = "https://cockpit-digital.local/schemas/v1/ui.schema.json"
	saveSchemaURL     = "https://cockpit-digital.local/schemas/v1/save.schema.json"
)

// Validator compiles and validates JSON payloads against the embedded Draft 2020-12 schemas.
type Validator struct {
	compiler    *jsonschema.Compiler
	trackSchema *jsonschema.Schema
	uiSchema    *jsonschema.Schema
	saveSchema  *jsonschema.Schema
	mu          sync.Mutex
	defCache    map[string]*jsonschema.Schema
}

// NewValidator loads and compiles the embedded v1 JSON Schemas.
func NewValidator() (*Validator, error) {
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)

	schemasFS := assets.SchemasV1FS()
	if err := addSchemaFromFS(c, schemasFS, "track.schema.json", trackSchemaURL); err != nil {
		return nil, err
	}
	if err := addSchemaFromFS(c, schemasFS, "protocol.schema.json", protocolSchemaURL); err != nil {
		return nil, err
	}
	if err := addSchemaFromFS(c, schemasFS, "ui.schema.json", uiSchemaURL); err != nil {
		return nil, err
	}
	if err := addSchemaFromFS(c, schemasFS, "save.schema.json", saveSchemaURL); err != nil {
		return nil, err
	}

	ts, err := c.Compile(trackSchemaURL)
	if err != nil {
		return nil, fmt.Errorf("compile track schema: %w", err)
	}
	us, err := c.Compile(uiSchemaURL)
	if err != nil {
		return nil, fmt.Errorf("compile ui schema: %w", err)
	}
	ss, err := c.Compile(saveSchemaURL)
	if err != nil {
		return nil, fmt.Errorf("compile save schema: %w", err)
	}

	return &Validator{
		compiler:    c,
		trackSchema: ts,
		uiSchema:    us,
		saveSchema:  ss,
		defCache:    make(map[string]*jsonschema.Schema),
	}, nil
}

func addSchemaFromFS(c *jsonschema.Compiler, fsys fs.FS, name, url string) error {
	raw, err := fs.ReadFile(fsys, name)
	if err != nil {
		return fmt.Errorf("read embedded schema %s: %w", name, err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("parse embedded schema %s: %w", name, err)
	}
	if err := c.AddResource(url, doc); err != nil {
		return fmt.Errorf("register schema %s: %w", name, err)
	}
	return nil
}

// ValidateTrack validates raw track JSON bytes against track.schema.json.
func (v *Validator) ValidateTrack(raw []byte) error {
	inst, err := decodeJSONValue(raw)
	if err != nil {
		return err
	}
	return v.trackSchema.Validate(inst)
}

// ValidateUIManifest validates raw ui.json bytes against ui.schema.json.
func (v *Validator) ValidateUIManifest(raw []byte) error {
	inst, err := decodeJSONValue(raw)
	if err != nil {
		return err
	}
	return v.uiSchema.Validate(inst)
}

// ValidateSave validates raw *.save.json bytes against save.schema.json.
func (v *Validator) ValidateSave(raw []byte) error {
	inst, err := decodeJSONValue(raw)
	if err != nil {
		return err
	}
	return v.saveSchema.Validate(inst)
}

// ValidateProtocolDef validates raw JSON bytes against #/$defs/<defName> in protocol.schema.json.
func (v *Validator) ValidateProtocolDef(defName string, raw []byte) error {
	schema, err := v.protocolDefSchema(defName)
	if err != nil {
		return err
	}
	inst, err := decodeJSONValue(raw)
	if err != nil {
		return err
	}
	return schema.Validate(inst)
}

func (v *Validator) protocolDefSchema(defName string) (*jsonschema.Schema, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if s, ok := v.defCache[defName]; ok {
		return s, nil
	}
	ref := protocolSchemaURL + "#/$defs/" + defName
	s, err := v.compiler.Compile(ref)
	if err != nil {
		return nil, fmt.Errorf("compile protocol definition %q: %w", defName, err)
	}
	v.defCache[defName] = s
	return s, nil
}

func decodeJSONValue(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var inst any
	if err := dec.Decode(&inst); err != nil {
		return nil, fmt.Errorf("JSON inválido: %w", err)
	}
	return inst, nil
}

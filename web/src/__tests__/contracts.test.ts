import { readdirSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import Ajv2020 from 'ajv/dist/2020';
import { describe, expect, it } from 'vitest';

const repoRoot = resolve(__dirname, '..', '..', '..');
const schemasDir = resolve(repoRoot, 'schemas', 'v1');
const fixturesDir = resolve(repoRoot, 'testdata', 'contracts');

function loadJson(path: string): unknown {
  return JSON.parse(readFileSync(path, 'utf8'));
}

function createValidator() {
  const ajv = new Ajv2020({ strict: false, allErrors: true });
  const trackSchema = loadJson(resolve(schemasDir, 'track.schema.json')) as Record<string, unknown>;
  const protocolSchema = loadJson(resolve(schemasDir, 'protocol.schema.json')) as Record<string, unknown>;
  const uiSchema = loadJson(resolve(schemasDir, 'ui.schema.json')) as Record<string, unknown>;
  const saveSchema = loadJson(resolve(schemasDir, 'save.schema.json')) as Record<string, unknown>;
  ajv.addSchema(trackSchema);
  ajv.addSchema(protocolSchema);
  ajv.addSchema(uiSchema);
  ajv.addSchema(saveSchema);
  return {
    validateTrack: ajv.compile(trackSchema),
    validateUi: ajv.compile(uiSchema),
    validateSave: ajv.compile(saveSchema),
    validateProtocolDef: (defName: string) => {
      const fn = ajv.getSchema(`https://cockpit-digital.local/schemas/v1/protocol.schema.json#/$defs/${defName}`);
      if (!fn) {
        throw new Error(`Protocol $defs/${defName} not found`);
      }
      return fn;
    },
  };
}

function defNameFromFixture(filename: string): string {
  const base = filename.replace(/\.json$/, '');
  const idx = base.indexOf('-');
  return idx > 0 ? base.slice(0, idx) : base;
}

describe('Cross-language JSON Schema Draft 2020-12 contracts (TypeScript)', () => {
  const { validateTrack, validateUi, validateProtocolDef } = createValidator();

  it('validates the embedded default tracks/interlagos.track.json', () => {
    const interlagos = loadJson(resolve(repoRoot, 'tracks', 'interlagos.track.json'));
    const ok = validateTrack(interlagos);
    expect(ok, JSON.stringify(validateTrack.errors)).toBe(true);
  });

  const validTrackFiles = readdirSync(resolve(fixturesDir, 'track', 'valid'));
  it.each(validTrackFiles)('accepts valid track fixture: %s', (file) => {
    const data = loadJson(resolve(fixturesDir, 'track', 'valid', file));
    const ok = validateTrack(data);
    expect(ok, JSON.stringify(validateTrack.errors)).toBe(true);
  });

  const invalidTrackFiles = readdirSync(resolve(fixturesDir, 'track', 'invalid'));
  it.each(invalidTrackFiles)('rejects invalid track fixture: %s', (file) => {
    const data = loadJson(resolve(fixturesDir, 'track', 'invalid', file));
    expect(validateTrack(data)).toBe(false);
  });

  const validProtocolFiles = readdirSync(resolve(fixturesDir, 'protocol', 'valid'));
  it.each(validProtocolFiles)('accepts valid protocol fixture: %s', (file) => {
    const def = defNameFromFixture(file);
    const validate = validateProtocolDef(def);
    const data = loadJson(resolve(fixturesDir, 'protocol', 'valid', file));
    const ok = validate(data);
    expect(ok, JSON.stringify(validate.errors)).toBe(true);
  });

  const invalidProtocolFiles = readdirSync(resolve(fixturesDir, 'protocol', 'invalid'));
  it.each(invalidProtocolFiles)('rejects invalid protocol fixture: %s', (file) => {
    const def = defNameFromFixture(file);
    const validate = validateProtocolDef(def);
    const data = loadJson(resolve(fixturesDir, 'protocol', 'invalid', file));
    expect(validate(data)).toBe(false);
  });

  const validUiFiles = readdirSync(resolve(fixturesDir, 'ui', 'valid'));
  it.each(validUiFiles)('accepts valid ui manifest fixture: %s', (file) => {
    const data = loadJson(resolve(fixturesDir, 'ui', 'valid', file));
    const ok = validateUi(data);
    expect(ok, JSON.stringify(validateUi.errors)).toBe(true);
  });

  const invalidUiFiles = readdirSync(resolve(fixturesDir, 'ui', 'invalid'));
  it.each(invalidUiFiles)('rejects invalid ui manifest fixture: %s', (file) => {
    const data = loadJson(resolve(fixturesDir, 'ui', 'invalid', file));
    expect(validateUi(data)).toBe(false);
  });
});

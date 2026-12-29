import { readdirSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import Ajv2020 from 'ajv/dist/2020';
import { describe, expect, it } from 'vitest';
import {
  canonicalizeJson,
  computeSaveIntegrityDigest,
  sha256Hex,
} from '../shared/saveIntegrity';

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
  const { validateTrack, validateUi, validateSave, validateProtocolDef } = createValidator();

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

  const validSaveFiles = readdirSync(resolve(fixturesDir, 'save', 'valid'));
  it.each(validSaveFiles)('accepts valid save fixture: %s', (file) => {
    const data = loadJson(resolve(fixturesDir, 'save', 'valid', file));
    const ok = validateSave(data);
    expect(ok, JSON.stringify(validateSave.errors)).toBe(true);
  });

  const invalidSaveFiles = readdirSync(resolve(fixturesDir, 'save', 'invalid'));
  it.each(invalidSaveFiles)('rejects invalid save fixture: %s', (file) => {
    const data = loadJson(resolve(fixturesDir, 'save', 'invalid', file));
    expect(validateSave(data)).toBe(false);
  });

  const jcsVectors = loadJson(resolve(fixturesDir, 'save', 'jcs-vectors.json')) as Array<{
    name: string;
    input: unknown;
    canonical: string;
    sha256: string;
  }>;
  it.each(jcsVectors)('matches RFC 8785 canonical JSON and SHA-256 vector: $name', (vec) => {
    const canonical = canonicalizeJson(vec.input);
    expect(canonical).toBe(vec.canonical);
    expect(sha256Hex(canonical)).toBe(vec.sha256);
  });

  it('computes identical save integrity digest regardless of key order, indentation, or embedded integrity block', () => {
    const raw = readFileSync(
      resolve(fixturesDir, 'save', 'valid', 'racing-no-integrity.save.json'),
      'utf8',
    );
    const parsed = JSON.parse(raw) as Record<string, unknown>;
    const digest1 = computeSaveIntegrityDigest(parsed);
    expect(digest1).toBe('fb4797061b2042e2ac7dd645fa6b5c78804f9027699166f22943f18fc875a11e');

    // Reorder top-level keys and add integrity block.
    const reordered: Record<string, unknown> = {
      integrity: { algorithm: 'sha256', digest: digest1 },
      track: parsed.track,
      events: parsed.events,
      state: parsed.state,
      settings: parsed.settings,
      savedAt: parsed.savedAt,
      schemaVersion: parsed.schemaVersion,
    };
    const digest2 = computeSaveIntegrityDigest(reordered);
    expect(digest2).toBe(digest1);
  });

  it('validates CarView and SavedCarState with gravelHex present and omitted', () => {
    const validateCarView = validateProtocolDef('CarView');
    const baseCarView = {
      pilotId: 'p1',
      name: 'Ayrton',
      color: 'yellow',
      gridPosition: 1,
      position: 1,
      q: 5,
      r: -11,
      direction: 4,
      gear: 0,
      vl: 5,
      limiterGear: 6,
      tireMismatch: false,
      status: 'gravel',
      tireType: 'slick',
      wear: { suspension: 1, tires: 1, spoiler: 1, brakes: 0 },
      reserveCar: true,
      lap: 1,
      started: true,
      progress: 0.12,
      gravelExitHex: { q: 5, r: -11 },
      gravelDir: 4,
    };
    expect(validateCarView(baseCarView), JSON.stringify(validateCarView.errors)).toBe(true);
    expect(
      validateCarView({ ...baseCarView, gravelHex: { q: 5, r: -12 } }),
      JSON.stringify(validateCarView.errors),
    ).toBe(true);

    const saveBase = loadJson(
      resolve(fixturesDir, 'save', 'valid', 'racing-no-integrity.save.json'),
    ) as { state: { cars: Array<Record<string, unknown>> } };
    expect(validateSave(saveBase), JSON.stringify(validateSave.errors)).toBe(true);

    const saveWithGravelHex = structuredClone(saveBase);
    saveWithGravelHex.state.cars[0] = {
      ...saveWithGravelHex.state.cars[0],
      status: 'gravel',
      gear: 0,
      gravelExitHex: { q: 6, r: 0 },
      gravelHex: { q: 6, r: 1 },
      gravelDir: 1,
    };
    expect(validateSave(saveWithGravelHex), JSON.stringify(validateSave.errors)).toBe(true);
  });
});

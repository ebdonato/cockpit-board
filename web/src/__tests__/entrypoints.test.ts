import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

const WEB_ROOT = resolve(__dirname, '..', '..');
const REPO_ROOT = resolve(WEB_ROOT, '..');

describe('Official MPA entrypoints & shared favicon source', () => {
  const entrypoints = [
    'index.html',
    'play.html',
    'host.html',
    'about.html',
    'guide.html',
    'create.html',
  ];

  for (const file of entrypoints) {
    it(`${file} declares SVG, ICO, and Apple touch favicons`, () => {
      const html = readFileSync(resolve(WEB_ROOT, file), 'utf8');
      expect(html).toContain('<link rel="icon" type="image/svg+xml" href="/favicon.svg"');
      expect(html).toContain('<link rel="icon" type="image/x-icon" href="/favicon.ico"');
      expect(html).toContain('<link rel="apple-touch-icon" href="/apple-touch-icon.png"');
    });
  }

  it('web/public/favicon.svg matches single source assets/icon/cockpit-icon.svg', () => {
    const source = readFileSync(resolve(REPO_ROOT, 'assets', 'icon', 'cockpit-icon.svg'), 'utf8').trim();
    const pub = readFileSync(resolve(WEB_ROOT, 'public', 'favicon.svg'), 'utf8').trim();
    expect(pub).toBe(source);
  });
});

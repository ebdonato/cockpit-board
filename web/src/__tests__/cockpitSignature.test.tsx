import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import {
  CockpitSignature,
  SIGNATURE_HEIGHT_PX,
  SIGNATURE_WIDTH_PX,
  sizeSignatureSvg,
} from '../board/CockpitSignature';

describe('CockpitSignature', () => {
  it('renders the kit art at the lobby display size, not at the kit size', () => {
    render(<CockpitSignature />);
    const art = screen.getByRole('img', { name: 'Cockpit' }).querySelector('svg');
    expect(art).not.toBeNull();
    expect(art!.getAttribute('width')).toBe('160');
    expect(art!.getAttribute('width')).toBe(String(SIGNATURE_WIDTH_PX));
    expect(art!.getAttribute('height')).toBe(String(SIGNATURE_HEIGHT_PX));
    expect(art!.getAttribute('aria-hidden')).toBe('true');
    expect(art!.getAttribute('viewBox')).toBe('0 0 996 256');
  });

  it('resizes the <svg> tag whatever its width/height values and attribute order', () => {
    const out = sizeSignatureSvg(
      '<svg height="300" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1000 300" width="1000"><path width="7" d="M0 0"/></svg>',
      200,
      60,
    );
    const svg = new DOMParser().parseFromString(out, 'image/svg+xml').documentElement;
    expect(svg.getAttribute('width')).toBe('200');
    expect(svg.getAttribute('height')).toBe('60');
    expect(svg.getAttribute('viewBox')).toBe('0 0 1000 300');
    expect(svg.getAttribute('aria-hidden')).toBe('true');
    expect(svg.getAttribute('focusable')).toBe('false');
    // Only the root tag is touched.
    expect(svg.querySelector('path')!.getAttribute('width')).toBe('7');
    expect(out.match(/\swidth="/g)).toHaveLength(2);
  });

  it('adds width/height when the <svg> tag has none', () => {
    const out = sizeSignatureSvg('<svg viewBox="0 0 10 10"><circle r="1"/></svg>', 20, 20);
    expect(out.startsWith('<svg viewBox="0 0 10 10" width="20" height="20"')).toBe(true);
  });

  it('fails loudly when there is no <svg> tag to resize', () => {
    expect(() => sizeSignatureSvg('<g><path d="M0 0"/></g>', 20, 20)).toThrow(/<svg>/);
  });
});

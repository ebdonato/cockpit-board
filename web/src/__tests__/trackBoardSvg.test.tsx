import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { TrackBoardSvg, type BoardCarRender } from '../board/TrackBoardSvg';
import { dirAngleDeg, hexCorners, hexToPixel } from '../board/hex';
import type { TrackDefinition } from '../shared/protocol';

const repoRoot = resolve(__dirname, '..', '..', '..');

function loadTrack(relPath: string): TrackDefinition {
  return JSON.parse(readFileSync(resolve(repoRoot, relPath), 'utf8')) as TrackDefinition;
}

describe('Procedural SVG Track Renderer (Mesa Grow Clássico)', () => {
  const interlagos = loadTrack('tracks/interlagos.track.json');
  const monza = loadTrack('testdata/contracts/track/valid/monza-pointy.json');
  const monaco = loadTrack('testdata/contracts/track/valid/monaco-palette.json');

  it('computes distinct flat-top and pointy-top hex geometry per ADR-0002', () => {
    const flatCorners = hexCorners(0, 0, 'flat-top', 18);
    const pointyCorners = hexCorners(0, 0, 'pointy-top', 18);

    // flat-top corner 0 is at angle 0° -> (R, 0); pointy-top corner 0 is at -30° -> (R*cos(-30°), -R/2)
    expect(flatCorners[0].x).toBeCloseTo(18, 3);
    expect(flatCorners[0].y).toBeCloseTo(0, 3);
    expect(pointyCorners[0].x).toBeCloseTo(18 * Math.cos(-Math.PI / 6), 3);
    expect(pointyCorners[0].y).toBeCloseTo(-9, 3);

    expect(dirAngleDeg(0, 'flat-top')).toBe(30);
    expect(dirAngleDeg(0, 'pointy-top')).toBe(0);

    const flatP = hexToPixel(1, 0, 'flat-top');
    const pointyP = hexToPixel(1, 0, 'pointy-top');
    expect(flatP.x).not.toBeCloseTo(pointyP.x, 1);
  });

  it('renders official flat-top Interlagos with -90° rotation, counter-rotated labels/markers, implicit Brita, oil, barriers, finish line, Boxes, and cars', () => {
    const cars: BoardCarRender[] = [
      {
        id: 'pilot-1',
        name: 'Ayrton',
        color: 'yellow',
        position: 1,
        q: 6,
        r: -11,
        direction: 3,
        gear: 1,
        status: 'racing',
        isActiveTurn: true,
      },
      {
        id: 'pilot-2',
        name: 'Alain',
        color: 'red',
        position: 2,
        q: 6,
        r: -9,
        direction: 3,
        gear: 0,
        status: 'oil_spin',
      },
      {
        id: 'pilot-3',
        name: 'Nigel',
        color: 'blue',
        position: 3,
        q: 8,
        r: -11,
        direction: 3,
        gear: 0,
        status: 'abandoned',
      },
    ];

    const { container } = render(
      <TrackBoardSvg track={interlagos} activeWeatherPoint={5} weather="sun" cars={cars} />,
    );

    const svg = container.querySelector('svg[data-track-id="interlagos-f1"]');
    expect(svg).not.toBeNull();
    expect(svg?.getAttribute('data-orientation')).toBe('flat-top');
    expect(svg?.getAttribute('preserveAspectRatio')).toBe('xMidYMid meet');

    // ViewBox must have positive landscape dimensions after -90° rotation (width > height!)
    const vb = (svg?.getAttribute('viewBox') ?? '').split(/\s+/).map(Number);
    expect(vb).toHaveLength(4);
    expect(vb[2]).toBeGreaterThan(vb[3]);

    // Outer rotation group applies displayRotationDeg = -90
    const rotGroup = container.querySelector('g[data-layer="track-rotation"]');
    expect(rotGroup?.getAttribute('transform')).toBe('rotate(-90)');

    // Implicit Brita silhouette layers (green Grow defaults, zero gravel hex grid)
    const gravelOuter = container.querySelector('g[data-layer="gravel-outer"]');
    const gravelFill = container.querySelector('g[data-layer="gravel-fill"]');
    expect(gravelOuter?.getAttribute('fill')).toBe('#22c55e');
    expect(gravelFill?.getAttribute('fill')).toBe('#0d6346');

    // Playable cells (242 total: 222 track + 20 pit)
    const cells = container.querySelectorAll('[data-cell]');
    expect(cells.length).toBe(242);
    const pitCells = container.querySelectorAll('[data-surface="pit"]');
    expect(pitCells.length).toBe(20);
    expect(pitCells[0].getAttribute('fill')).toBe('#78623d');

    // Oil slicks (8)
    expect(container.querySelectorAll('[data-oil="true"]').length).toBe(8);

    // Barriers (14 zebra Muros)
    expect(container.querySelectorAll('[data-barrier]').length).toBe(14);

    // Finish edges (checkered on asphalt + dashed on pit)
    expect(container.querySelectorAll('[data-finish-kind="asphalt"]').length).toBe(5);
    expect(container.querySelectorAll('[data-finish-kind="pit"]').length).toBe(3);

    // Grid slots (6) with counter-rotated upright numbers
    const gridLabels = container.querySelectorAll('[data-grid-label]');
    expect(gridLabels.length).toBe(6);
    gridLabels.forEach((el) => {
      expect(el.getAttribute('transform')).toContain('rotate(90)');
    });

    // Weather point badges (6) counter-rotated upright, active WP #5 highlighted
    const wpBadges = container.querySelectorAll('[data-wp-badge]');
    expect(wpBadges.length).toBe(6);
    wpBadges.forEach((el) => {
      expect(el.getAttribute('transform')).toContain('rotate(90)');
    });
    const activeWp = container.querySelector('[data-wp-badge="5"]');
    expect(activeWp?.getAttribute('data-active')).toBe('true');

    // Corner labels (8) & BOXES label all counter-rotated by +90° (negating -90°)
    const cornerLabels = container.querySelectorAll('[data-corner-label]');
    expect(cornerLabels.length).toBe(8);
    cornerLabels.forEach((el) => {
      expect(el.getAttribute('transform')).toContain('rotate(90)');
    });
    const boxesLabel = container.querySelector('[data-boxes-label]');
    expect(boxesLabel?.getAttribute('transform')).toContain('rotate(90)');
    expect(boxesLabel?.textContent).toBe('BOXES');

    // Cars: abandoned car hidden, 2 active cars rendered with counter-rotated position badge
    const renderedCars = container.querySelectorAll('[data-car-id]');
    expect(renderedCars.length).toBe(2);
    expect(container.querySelector('[data-car-id="pilot-3"]')).toBeNull();
    const carBadge = container.querySelector('[data-car-id="pilot-1"] [data-car-badge]');
    expect(carBadge?.getAttribute('transform')).toContain('rotate(90)');
  });

  it('draws every car on the Pista with a light contrast outline, including the Branco car', () => {
    const cars: BoardCarRender[] = [
      { id: 'pilot-white', name: 'Ayrton', color: 'white', position: 1, q: 6, r: -11, direction: 3, gear: 1, status: 'racing' },
      { id: 'pilot-red', name: 'Alain', color: 'red', position: 2, q: 6, r: -9, direction: 3, gear: 0, status: 'pit' },
    ];

    const { container } = render(<TrackBoardSvg track={interlagos} cars={cars} />);

    for (const id of ['pilot-white', 'pilot-red']) {
      const outline = container.querySelector(`[data-car-id="${id}"] [data-car-outline="contrast"]`);
      expect(outline, `car ${id} has a contrast outline`).not.toBeNull();
      expect(outline?.getAttribute('stroke')).toBe('#f8fafc');
    }
  });

  it('paints each car nose tip in its Equipe contrast color, dark on the Branco car', () => {
    const cars: BoardCarRender[] = [
      { id: 'pilot-white', name: 'Ayrton', color: 'white', position: 1, q: 6, r: -11, direction: 3, gear: 1, status: 'racing' },
      { id: 'pilot-red', name: 'Alain', color: 'red', position: 2, q: 6, r: -9, direction: 3, gear: 0, status: 'racing' },
    ];

    const { container } = render(<TrackBoardSvg track={interlagos} cars={cars} />);

    const nose = (id: string) => container.querySelector(`[data-car-id="${id}"] [data-car-nose]`)?.getAttribute('fill');
    expect(nose('pilot-white')).toBe('#0f172a');
    expect(nose('pilot-red')).toBe('#ffffff');
  });

  it('draws the intention preview ghost car with the same contrast outline', () => {
    const { container } = render(
      <TrackBoardSvg
        track={interlagos}
        intentPreview={{
          carColor: 'white',
          from: { q: 6, r: -11 },
          path: [{ q: 6, r: -10 }],
          direction: 3,
          label: '1 casa',
          tone: 'ok',
        }}
      />,
    );

    const outline = container.querySelector('[data-layer="intent-preview"] [data-car-outline="contrast"]');
    expect(outline).not.toBeNull();
    expect(outline?.getAttribute('stroke')).toBe('#f8fafc');
  });

  it('renders pointy-top Monza without rotation cleanly', () => {
    const { container } = render(<TrackBoardSvg track={monza} weather="rain" />);

    const svg = container.querySelector('svg[data-track-id="monza-pointy-custom"]');
    expect(svg).not.toBeNull();
    expect(svg?.getAttribute('data-orientation')).toBe('pointy-top');

    const rotGroup = container.querySelector('g[data-layer="track-rotation"]');
    expect(rotGroup?.getAttribute('transform')).toBe('rotate(0)');

    expect(container.querySelectorAll('[data-cell]').length).toBe(monza.cells.length);
    expect(container.querySelectorAll('[data-wp-badge]').length).toBe(6);
    expect(container.querySelectorAll('[data-grid-label]').length).toBe(6);

    // Rain overlay rendered when weather === 'rain'
    expect(container.querySelector('[data-layer="rain-overlay"]')).not.toBeNull();
  });

  it('respects custom visual.palette colors on Monaco', () => {
    const { container } = render(<TrackBoardSvg track={monaco} />);

    const svg = container.querySelector('svg[data-track-id="monaco-street-custom"]');
    expect(svg).not.toBeNull();

    const bgPatternRect = container.querySelector('pattern#growPinstripe rect');
    expect(bgPatternRect?.getAttribute('fill')).toBe('#0a2233');

    const gravelFill = container.querySelector('g[data-layer="gravel-fill"]');
    expect(gravelFill?.getAttribute('fill')).toBe('#164e63');

    // Pick a regular asphalt cell (not grid, not weather point) and a pit cell
    const regularTrackCell = container.querySelector('[data-surface="track"][data-special="none"]');
    expect(regularTrackCell?.getAttribute('fill')).toBe('#475569');

    const pitCell = container.querySelector('[data-surface="pit"]');
    expect(pitCell?.getAttribute('fill')).toBe('#785a3a');
  });
});

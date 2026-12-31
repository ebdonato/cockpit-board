import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { render } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { TrackBoardSvg, type BoardCarRender } from '../board/TrackBoardSvg';
import {
  INTERNAL_WALL_GRAVEL_RATIO,
  HEX_R,
  computeViewBox,
  dirAngleDeg,
  hexCorners,
  hexToPixel,
  rotatePoint,
  AXIAL_DIRS,
  cellKey,
} from '../board/hex';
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

    // Playable cells (345 total: 324 track + 21 pit)
    const cells = container.querySelectorAll('[data-cell]');
    expect(cells.length).toBe(345);
    const pitCells = container.querySelectorAll('[data-surface="pit"]');
    expect(pitCells.length).toBe(21);
    expect(pitCells[0].getAttribute('fill')).toBe('#78623d');

    // Oil slicks (8)
    expect(container.querySelectorAll('[data-oil="true"]').length).toBe(8);

    // Barriers (0 on physical Interlagos: pit wall & Pinheirinho divider are 1-hex Brita strips)
    expect(container.querySelectorAll('[data-barrier]').length).toBe(0);

    // Finish edges (checkered on asphalt + dashed on pit)
    expect(container.querySelectorAll('[data-finish-kind="asphalt"]').length).toBe(7);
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

  it('splits Prévia de Jogada layers around cars and renders destination car with dashed pulsing ring and directional arrow', () => {
    const cars: BoardCarRender[] = [
      {
        id: 'pilot-1',
        name: 'Ayrton',
        color: 'yellow',
        position: 1,
        q: 5,
        r: -11,
        direction: 3,
        gear: 2,
        status: 'racing',
        isActiveTurn: true,
      },
    ];

    const { container } = render(
      <TrackBoardSvg
        track={interlagos}
        cars={cars}
        intentPreview={{
          carId: 'pilot-1',
          carColor: 'yellow',
          from: { q: 5, r: -11 },
          path: [
            { q: 4, r: -11 },
            { q: 3, r: -11 },
          ],
          direction: 3,
          label: '2ª · Livre',
          tone: 'ok',
        }}
      />,
    );

    const cellsLayer = container.querySelector('g[data-layer="intent-preview-cells"]');
    const carsLayer = container.querySelector('g[data-layer="cars"]');
    const previewLayer = container.querySelector('g[data-layer="intent-preview"]');

    expect(cellsLayer).not.toBeNull();
    expect(carsLayer).not.toBeNull();
    expect(previewLayer).not.toBeNull();

    // Hex highlights sit BEFORE cars; foreground preview sits AFTER cars
    expect(cellsLayer!.compareDocumentPosition(carsLayer!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(carsLayer!.compareDocumentPosition(previewLayer!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();

    // Highlighted hex polygons live in the under-car layer
    expect(cellsLayer!.querySelectorAll('polygon').length).toBe(2);

    // Foreground layer has animated dashed trail, directional arrow, pulsing dashed ring, destination car (~0.95 opacity, no shadow/badge), and summary pill
    expect(previewLayer!.querySelector('polyline.svg-march')).not.toBeNull();
    expect(previewLayer!.querySelector('[data-intent-arrow="true"]')).not.toBeNull();

    const ring = previewLayer!.querySelector('[data-intent-ring="true"]');
    expect(ring).not.toBeNull();
    expect(ring?.getAttribute('stroke')).toBe('#22c55e');
    expect(ring?.getAttribute('stroke-dasharray')).toBeTruthy();
    expect(ring?.classList.contains('svg-pulse')).toBe(true);

    const destCar = previewLayer!.querySelector('[data-intent-destination="true"]');
    expect(destCar).not.toBeNull();
    expect(Number(destCar?.getAttribute('opacity'))).toBeCloseTo(0.95, 2);
    expect(destCar?.querySelector('[data-car-outline="contrast"]')).not.toBeNull();
    expect(destCar?.querySelector('ellipse')).toBeNull();
    expect(destCar?.querySelector('[data-car-badge]')).toBeNull();
    expect(previewLayer!.textContent).toContain('2ª · Livre');
  });

  it('dims the origin car to a bare silhouette on displaced moves while keeping other cars at 100% opacity', () => {
    const cars: BoardCarRender[] = [
      {
        id: 'pilot-1',
        name: 'Ayrton',
        color: 'yellow',
        position: 1,
        q: 5,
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
        q: 5,
        r: -9,
        direction: 3,
        gear: 2,
        status: 'racing',
        isActiveTurn: false,
      },
    ];

    const { container } = render(
      <TrackBoardSvg
        track={interlagos}
        cars={cars}
        intentPreview={{
          carId: 'pilot-1',
          carColor: 'yellow',
          from: { q: 5, r: -11 },
          path: [{ q: 4, r: -11 }],
          direction: 3,
          label: '1ª · Livre',
          tone: 'ok',
        }}
      />,
    );

    const originCar = container.querySelector('[data-car-id="pilot-1"]');
    expect(originCar).not.toBeNull();
    const originOpacity = Number(originCar?.getAttribute('opacity'));
    expect(originOpacity).toBeGreaterThanOrEqual(0.15);
    expect(originOpacity).toBeLessThanOrEqual(0.2);
    expect(originCar?.querySelector('ellipse')).toBeNull();
    expect(originCar?.querySelector('[data-car-outline="contrast"]')).toBeNull();
    expect(originCar?.querySelector('circle.svg-pulse')).toBeNull();
    expect(originCar?.querySelector('[data-car-badge]')).toBeNull();
    expect(originCar?.textContent).toBe('');

    // Rival car stays completely intact at 100% opacity
    const rivalCar = container.querySelector('[data-car-id="pilot-2"]');
    expect(rivalCar).not.toBeNull();
    expect(rivalCar?.getAttribute('opacity')).toBeNull();
    expect(rivalCar?.querySelector('[data-car-outline="contrast"]')).not.toBeNull();
    expect(rivalCar?.querySelector('[data-car-badge]')).not.toBeNull();
  });

  it('hides the origin car 100% when origin and destination coincide visually (oil_straighten, PM in Boxes, step-1 collision)', () => {
    const cases: Array<{
      name: string;
      car: BoardCarRender;
      preview: NonNullable<Parameters<typeof TrackBoardSvg>[0]['intentPreview']>;
      expectedRingStroke: string;
    }> = [
      {
        name: 'oil_straighten (dark Equipe on oil slick)',
        car: {
          id: 'pilot-oil',
          name: 'Lutus',
          color: 'black',
          position: 1,
          q: 6,
          r: -9,
          direction: 3,
          gear: 0,
          status: 'oil_spin',
          isActiveTurn: true,
        },
        preview: {
          carId: 'pilot-oil',
          carColor: 'black',
          from: { q: 6, r: -9 },
          path: [{ q: 6, r: -9 }],
          direction: 4,
          label: 'PM · SO',
          tone: 'warn',
        },
        expectedRingStroke: '#f59e0b',
      },
      {
        name: 'PM stop in Boxes',
        car: {
          id: 'pilot-pit',
          name: 'Raza',
          color: 'white',
          position: 2,
          q: 2,
          r: -12,
          direction: 3,
          gear: 0,
          status: 'pit',
          isActiveTurn: true,
        },
        preview: {
          carId: 'pilot-pit',
          carColor: 'white',
          from: { q: 2, r: -12 },
          path: [{ q: 2, r: -12 }],
          direction: 3,
          label: 'PM · Box',
          tone: 'pit',
        },
        expectedRingStroke: '#c084fc',
      },
      {
        name: 'step-1 collision on same Casa',
        car: {
          id: 'pilot-col',
          name: 'Ayrton',
          color: 'yellow',
          position: 3,
          q: 5,
          r: -11,
          direction: 3,
          gear: 1,
          status: 'racing',
          isActiveTurn: true,
        },
        preview: {
          carId: 'pilot-col',
          carColor: 'yellow',
          from: { q: 5, r: -11 },
          path: [{ q: 5, r: -11 }],
          direction: 3,
          label: '1ª · Colisão',
          tone: 'danger',
        },
        expectedRingStroke: '#ef4444',
      },
    ];

    for (const tc of cases) {
      const { container, unmount } = render(
        <TrackBoardSvg track={interlagos} cars={[tc.car]} intentPreview={tc.preview} />,
      );

      // Origin car is completely hidden (including arcs, rings, badge, ÓLEO/BOX pill)
      expect(container.querySelector(`[data-car-id="${tc.car.id}"]`), tc.name).toBeNull();

      // No directional arrow or trail when origin and destination coincide
      const previewLayer = container.querySelector('g[data-layer="intent-preview"]');
      expect(previewLayer, tc.name).not.toBeNull();
      expect(previewLayer!.querySelector('[data-intent-arrow="true"]'), tc.name).toBeNull();
      expect(previewLayer!.querySelector('polyline.svg-march'), tc.name).toBeNull();

      // Destination car + pulsing dashed ring + contrast outline preserved
      const ring = previewLayer!.querySelector('[data-intent-ring="true"]');
      expect(ring?.getAttribute('stroke'), tc.name).toBe(tc.expectedRingStroke);
      const destCar = previewLayer!.querySelector('[data-intent-destination="true"]');
      expect(destCar?.querySelector('[data-car-outline="contrast"]')?.getAttribute('stroke'), tc.name).toBe('#f8fafc');
      expect(previewLayer!.textContent, tc.name).toContain(tc.preview.label);

      unmount();
    }
  });

  it('keeps dimmed origin silhouette and directional arrow on gravel return to self and step-1 wall/gravel exit', () => {
    // 1. Gravel return to the same exit hex (origin is visually displaced into Brita)
    const gravelCar: BoardCarRender = {
      id: 'pilot-gravel',
      name: 'Raza',
      color: 'white',
      position: 1,
      q: 5,
      r: -11,
      direction: 3,
      gear: 0,
      status: 'gravel',
      gravelDir: 1,
      isActiveTurn: true,
    };

    const { container: c1, unmount: u1 } = render(
      <TrackBoardSvg
        track={interlagos}
        cars={[gravelCar]}
        intentPreview={{
          carId: 'pilot-gravel',
          carColor: 'white',
          from: { q: 5, r: -11 },
          path: [{ q: 5, r: -11 }],
          direction: 3,
          label: '1ª · Livre',
          tone: 'ok',
        }}
      />,
    );

    const gravelOrigin = c1.querySelector('[data-car-id="pilot-gravel"]');
    expect(gravelOrigin).not.toBeNull();
    expect(Number(gravelOrigin?.getAttribute('opacity'))).toBeCloseTo(0.18, 2);
    expect(gravelOrigin?.querySelector('[data-car-outline="contrast"]')).toBeNull();
    expect(gravelOrigin?.querySelector('[data-car-badge]')).toBeNull();
    expect(gravelOrigin?.querySelector('circle')).toBeNull(); // no gravel ring or turn ring
    expect(gravelOrigin?.textContent).toBe(''); // no BRITA pill

    const gravelPreview = c1.querySelector('g[data-layer="intent-preview"]');
    expect(gravelPreview?.querySelector('polyline.svg-march')).not.toBeNull();
    expect(gravelPreview?.querySelector('[data-intent-arrow="true"]')).not.toBeNull();

    // Light Equipe (Branco/Raza) destination preserves white contrast outline & dark nose tip
    const gravelDest = gravelPreview?.querySelector('[data-intent-destination="true"]');
    expect(gravelDest?.querySelector('[data-car-outline="contrast"]')?.getAttribute('stroke')).toBe('#f8fafc');
    expect(gravelDest?.querySelector('[data-car-nose]')?.getAttribute('fill')).toBe('#0f172a');
    u1();

    // 2. Step-1 wall/gravel exit (from === path[0], gravelExitTo displaces destination)
    const wallCar: BoardCarRender = {
      id: 'pilot-wall',
      name: 'Ayrton',
      color: 'yellow',
      position: 1,
      q: 5,
      r: -11,
      direction: 2,
      gear: 1,
      status: 'racing',
      isActiveTurn: true,
    };

    const { container: c2, unmount: u2 } = render(
      <TrackBoardSvg
        track={interlagos}
        cars={[wallCar]}
        intentPreview={{
          carId: 'pilot-wall',
          carColor: 'yellow',
          from: { q: 5, r: -11 },
          path: [{ q: 5, r: -11 }],
          direction: 2,
          label: '1ª · Brita',
          tone: 'danger',
          gravelExitTo: { q: 5, r: -12 },
        }}
      />,
    );

    const wallOrigin = c2.querySelector('[data-car-id="pilot-wall"]');
    expect(wallOrigin).not.toBeNull();
    expect(Number(wallOrigin?.getAttribute('opacity'))).toBeCloseTo(0.18, 2);

    const wallPreview = c2.querySelector('g[data-layer="intent-preview"]');
    expect(wallPreview?.querySelector('[data-intent-arrow="true"]')).not.toBeNull();
    expect(wallPreview?.querySelector('[data-intent-ring="true"]')?.getAttribute('stroke')).toBe('#ef4444');
    u2();
  });

  it('renders pointy-top Monza without rotation cleanly', () => {
    const { container } = render(<TrackBoardSvg track={monza} weather="rain" />);

    const svg = container.querySelector('svg[data-track-id="monza-pointy-custom"]');
    expect(svg).not.toBeNull();
    expect(svg?.getAttribute('data-orientation')).toBe('pointy-top');

    const rotGroup = container.querySelector('g[data-layer="track-rotation"]');
    expect(rotGroup?.getAttribute('transform')).toBe('rotate(0)');

    expect(container.querySelectorAll('[data-cell]').length).toBe(monza.cells.length);
    expect(container.querySelectorAll('[data-barrier]').length).toBe(monza.barriers.length);
    expect(monza.barriers.length).toBeGreaterThan(0);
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

  it('positions external gravelHex car at 100% center, draws one virtual dashed hex, widens Brita bands, and omits dashed circle', () => {
    const gravelHex = { q: 4, r: -12 };
    const expectedPx = hexToPixel(gravelHex.q, gravelHex.r, interlagos.orientation, HEX_R);
    const cars: BoardCarRender[] = [
      {
        id: 'pilot-ext',
        name: 'Ayrton',
        color: 'yellow',
        position: 1,
        q: 4,
        r: -11,
        direction: 4,
        gear: 0,
        status: 'gravel',
        gravelHex,
        gravelDir: 4,
      },
    ];

    const { container } = render(<TrackBoardSvg track={interlagos} cars={cars} />);

    // Widened implicit Brita bands
    expect(container.querySelector('g[data-layer="gravel-outer"]')?.getAttribute('stroke-width')).toBe('76');
    expect(container.querySelector('g[data-layer="gravel-fill"]')?.getAttribute('stroke-width')).toBe('68');

    // Car sits at 100% center of gravelHex
    const carEl = container.querySelector('[data-car-id="pilot-ext"]');
    expect(carEl).not.toBeNull();
    const match = /translate\(([-\d.]+),([-\d.]+)\)/.exec(carEl?.getAttribute('transform') ?? '');
    expect(match).not.toBeNull();
    expect(Number(match![1])).toBeCloseTo(expectedPx.x, 1);
    expect(Number(match![2])).toBeCloseTo(expectedPx.y, 1);

    // Virtual dashed hex layer sits before cars and renders polygon for gravelHex
    const virtualLayer = container.querySelector('g[data-layer="gravel-virtual-hexes"]');
    const carsLayer = container.querySelector('g[data-layer="cars"]');
    expect(virtualLayer).not.toBeNull();
    expect(virtualLayer!.compareDocumentPosition(carsLayer!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    const hexNode = virtualLayer?.querySelector('[data-gravel-hex="4,-12"] polygon');
    expect(hexNode).not.toBeNull();
    expect(hexNode?.getAttribute('stroke-dasharray')).toBe('4 3');

    // Shared BRITA tag lives on the virtual hex group; car omits per-car BRITA tag and legacy dashed red circle
    expect(virtualLayer?.querySelector('[data-gravel-hex="4,-12"]')?.textContent).toContain('BRITA');
    expect(carEl?.textContent).not.toContain('BRITA');
    expect(carEl?.querySelector('circle[stroke="#f87171"]')).toBeNull();
  });

  it('positions internal Muro gravel car at 44% toward gravelDir with dashed circle and no virtual gravel hex', () => {
    const basePx = hexToPixel(5, -9, interlagos.orientation, HEX_R);
    const dirPx = hexToPixel(5 + AXIAL_DIRS[1].dq, -9 + AXIAL_DIRS[1].dr, interlagos.orientation, HEX_R);
    const expectedX = basePx.x + (dirPx.x - basePx.x) * INTERNAL_WALL_GRAVEL_RATIO;
    const expectedY = basePx.y + (dirPx.y - basePx.y) * INTERNAL_WALL_GRAVEL_RATIO;

    const cars: BoardCarRender[] = [
      {
        id: 'pilot-wall',
        name: 'Alain',
        color: 'red',
        position: 2,
        q: 5,
        r: -9,
        direction: 1,
        gear: 0,
        status: 'gravel',
        gravelDir: 1,
      },
    ];

    const { container } = render(<TrackBoardSvg track={interlagos} cars={cars} />);

    const carEl = container.querySelector('[data-car-id="pilot-wall"]');
    const match = /translate\(([-\d.]+),([-\d.]+)\)/.exec(carEl?.getAttribute('transform') ?? '');
    expect(match).not.toBeNull();
    expect(Number(match![1])).toBeCloseTo(expectedX, 1);
    expect(Number(match![2])).toBeCloseTo(expectedY, 1);

    // No virtual dashed hex polygon for internal Muro
    expect(container.querySelectorAll('[data-gravel-hex]').length).toBe(0);

    // Keeps dashed red circle and BRITA tag
    expect(carEl?.querySelector('circle[stroke="#f87171"]')).not.toBeNull();
    expect(carEl?.textContent).toContain('BRITA');
  });

  it('applies deterministic non-overlapping offsets when multiple cars share the same gravelHex or internal Muro', () => {
    const sharedHex = { q: 4, r: -12 };
    const hexCars: BoardCarRender[] = [
      { id: 'p-a', name: 'A', color: 'yellow', position: 1, q: 4, r: -11, direction: 4, gear: 0, status: 'gravel', gravelHex: sharedHex, gravelDir: 4 },
      { id: 'p-b', name: 'B', color: 'red', position: 2, q: 4, r: -11, direction: 4, gear: 0, status: 'gravel', gravelHex: sharedHex, gravelDir: 4 },
      { id: 'p-c', name: 'C', color: 'blue', position: 3, q: 5, r: -9, direction: 1, gear: 0, status: 'gravel', gravelDir: 1 },
      { id: 'p-d', name: 'D', color: 'green', position: 4, q: 5, r: -9, direction: 1, gear: 0, status: 'gravel', gravelDir: 1 },
    ];

    const { container } = render(<TrackBoardSvg track={interlagos} cars={hexCars} />);
    const parsePos = (id: string) => {
      const m = /translate\(([-\d.]+),([-\d.]+)\)/.exec(
        container.querySelector(`[data-car-id="${id}"]`)?.getAttribute('transform') ?? '',
      );
      return { x: Number(m![1]), y: Number(m![2]) };
    };

    // Only one shared virtual hex polygon and one shared BRITA tag for p-a and p-b
    expect(container.querySelectorAll('[data-gravel-hex="4,-12"]').length).toBe(1);
    const sharedHexEl = container.querySelector('[data-gravel-hex="4,-12"]');
    expect(sharedHexEl?.textContent).toContain('BRITA');
    expect(container.querySelector('[data-car-id="p-a"]')?.textContent).not.toContain('BRITA');
    expect(container.querySelector('[data-car-id="p-b"]')?.textContent).not.toContain('BRITA');

    // Distinct separated positions (~14px apart for 2 cars)
    const a = parsePos('p-a');
    const b = parsePos('p-b');
    expect(Math.hypot(a.x - b.x, a.y - b.y)).toBeCloseTo(14, 0);

    const c = parsePos('p-c');
    const d = parsePos('p-d');
    expect(Math.hypot(c.x - d.x, c.y - d.y)).toBeCloseTo(14, 0);
  });

  it('encloses every adjacent external gravelHex around outer cells within viewBox with margin on Interlagos and Monza', () => {
    for (const track of [interlagos, monza]) {
      const rotDeg = track.visual?.displayRotationDeg ?? 0;
      const vb = computeViewBox(track, rotDeg, HEX_R);
      const cellSet = new Set(track.cells.map((c) => cellKey(c.q, c.r)));
      for (const cell of track.cells) {
        for (const d of AXIAL_DIRS) {
          const nq = cell.q + d.dq;
          const nr = cell.r + d.dr;
          if (cellSet.has(cellKey(nq, nr))) continue;
          const gp = hexToPixel(nq, nr, track.orientation, HEX_R);
          const rp = rotatePoint(gp.x, gp.y, rotDeg);
          expect(rp.x - HEX_R * 1.1).toBeGreaterThanOrEqual(vb.minX);
          expect(rp.x + HEX_R * 1.1).toBeLessThanOrEqual(vb.minX + vb.width);
          expect(rp.y - HEX_R * 1.1).toBeGreaterThanOrEqual(vb.minY);
          expect(rp.y + HEX_R * 1.1).toBeLessThanOrEqual(vb.minY + vb.height);
        }
      }
    }
  });

  it('places intentPreview destination at 100% for off-track gravelExitTo and 44% for internal Muro gravelExitTo', () => {
    const parseDestPos = (root: HTMLElement) => {
      const m = /translate\(([-\d.]+),([-\d.]+)\)/.exec(
        root.querySelector('[data-intent-destination="true"]')?.getAttribute('transform') ?? '',
      );
      expect(m).not.toBeNull();
      return { x: Number(m![1]), y: Number(m![2]) };
    };

    // External Brita: (4,-12) is not playable -> 100% exact center
    const extPx = hexToPixel(4, -12, interlagos.orientation, HEX_R);
    const { container: cExt, unmount: uExt } = render(
      <TrackBoardSvg
        track={interlagos}
        cars={[{ id: 'p1', name: 'Ayrton', color: 'yellow', position: 1, q: 4, r: -11, direction: 4, gear: 1, status: 'racing', isActiveTurn: true }]}
        intentPreview={{
          carId: 'p1',
          carColor: 'yellow',
          from: { q: 4, r: -11 },
          path: [{ q: 4, r: -11 }],
          direction: 4,
          label: '1ª · Brita',
          tone: 'danger',
          gravelExitTo: { q: 4, r: -12 },
        }}
      />,
    );
    const extDest = parseDestPos(cExt);
    expect(extDest.x).toBeCloseTo(extPx.x, 1);
    expect(extDest.y).toBeCloseTo(extPx.y, 1);
    uExt();

    // Internal Muro: (5,-8) is playable (asphalt) -> 44% from (5,-9) toward (5,-8)
    const fromPx = hexToPixel(5, -9, interlagos.orientation, HEX_R);
    const pitPx = hexToPixel(5, -8, interlagos.orientation, HEX_R);
    const wallExpectedX = fromPx.x + (pitPx.x - fromPx.x) * INTERNAL_WALL_GRAVEL_RATIO;
    const wallExpectedY = fromPx.y + (pitPx.y - fromPx.y) * INTERNAL_WALL_GRAVEL_RATIO;
    const { container: cWall, unmount: uWall } = render(
      <TrackBoardSvg
        track={interlagos}
        cars={[{ id: 'p1', name: 'Ayrton', color: 'yellow', position: 1, q: 5, r: -9, direction: 1, gear: 1, status: 'racing', isActiveTurn: true }]}
        intentPreview={{
          carId: 'p1',
          carColor: 'yellow',
          from: { q: 5, r: -9 },
          path: [{ q: 5, r: -9 }],
          direction: 1,
          label: '1ª · Brita',
          tone: 'danger',
          gravelExitTo: { q: 5, r: -8 },
        }}
      />,
    );
    const wallDest = parseDestPos(cWall);
    expect(wallDest.x).toBeCloseTo(wallExpectedX, 1);
    expect(wallDest.y).toBeCloseTo(wallExpectedY, 1);
    uWall();
  });
});

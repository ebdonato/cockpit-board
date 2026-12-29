import { act, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it } from 'vitest';
import { HEX_R, INTERNAL_WALL_GRAVEL_RATIO, hexToPixel } from '../board/hex';
import type { RoomSnapshot } from '../shared/protocol';
import {
  MockWS,
  interlagosTrack,
  makeRace,
  makeRoom,
  renderBoardWithFakeAudio,
} from './fixtures/boardTestHarness';

function mountBoardWithSnapshot(room: RoomSnapshot) {
  const view = renderBoardWithFakeAudio({ initialRoom: room });
  const ws = MockWS.instances[0];
  act(() => {
    ws.open();
    ws.receive({ type: 'snapshot', room });
  });
  return { ...view, ws };
}

describe('BoardApp — Prévia de Jogada via WebSocket (Spec #57)', () => {
  beforeEach(() => {
    MockWS.instances = [];
  });

  it('dims the active car during a normal move Prévia de Jogada, keeps rivals at 100%, and restores on actionId: null', async () => {
    const race = makeRace('racing');
    const room = makeRoom(1, race);
    const { container, ws } = mountBoardWithSnapshot(room);

    await waitFor(() => {
      expect(container.querySelector('[data-car-id="pilot-1"]')).not.toBeNull();
    });

    // Baseline: pilot-1 has full opacity, contrast outline, badge, active turn ring, and bottom pill
    const beforeCar = container.querySelector('[data-car-id="pilot-1"]');
    expect(beforeCar?.getAttribute('opacity')).toBeNull();
    expect(beforeCar?.querySelector('[data-car-outline="contrast"]')).not.toBeNull();
    expect(beforeCar?.querySelector('[data-car-badge]')).not.toBeNull();
    expect(beforeCar?.querySelector('circle.svg-pulse')).not.toBeNull();

    // Send live move intent
    act(() => {
      ws.receive({
        type: 'intent',
        pilotId: 'pilot-1',
        actionId: 'move-g2-b0-d3',
        preview: {
          type: 'move',
          gear: 2,
          useBrake: false,
          direction: 3,
          relativeAngleDeg: 0,
          steps: 2,
          from: { q: 5, r: -11 },
          path: [
            { q: 4, r: -11 },
            { q: 3, r: -11 },
          ],
          destination: { q: 3, r: -11 },
          outcome: 'track',
        },
      });
    });

    await waitFor(() => {
      expect(container.querySelector('g[data-layer="intent-preview"]')).not.toBeNull();
    });

    // Layer order: cells under cars, foreground preview above cars
    const cellsLayer = container.querySelector('g[data-layer="intent-preview-cells"]')!;
    const carsLayer = container.querySelector('g[data-layer="cars"]')!;
    const previewLayer = container.querySelector('g[data-layer="intent-preview"]')!;
    expect(cellsLayer.compareDocumentPosition(carsLayer) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(carsLayer.compareDocumentPosition(previewLayer) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();

    // Active car dimmed to bare silhouette
    const dimmedCar = container.querySelector('[data-car-id="pilot-1"]');
    expect(dimmedCar).not.toBeNull();
    expect(Number(dimmedCar?.getAttribute('opacity'))).toBeCloseTo(0.18, 2);
    expect(dimmedCar?.querySelector('[data-car-outline="contrast"]')).toBeNull();
    expect(dimmedCar?.querySelector('[data-car-badge]')).toBeNull();
    expect(dimmedCar?.querySelector('circle.svg-pulse')).toBeNull();

    // Rival car untouched at 100% opacity
    const rivalCar = container.querySelector('[data-car-id="pilot-2"]');
    expect(rivalCar?.getAttribute('opacity')).toBeNull();
    expect(rivalCar?.querySelector('[data-car-outline="contrast"]')).not.toBeNull();
    expect(rivalCar?.querySelector('[data-car-badge]')).not.toBeNull();

    // Foreground preview has directional arrow and green pulsing dashed ring
    expect(previewLayer.querySelector('[data-intent-arrow="true"]')).not.toBeNull();
    expect(previewLayer.querySelector('[data-intent-ring="true"]')?.getAttribute('stroke')).toBe('#22c55e');

    // Clear intent -> immediate full restoration
    act(() => {
      ws.receive({ type: 'intent', pilotId: 'pilot-1', actionId: null });
    });

    await waitFor(() => {
      expect(container.querySelector('g[data-layer="intent-preview"]')).toBeNull();
    });

    const restoredCar = container.querySelector('[data-car-id="pilot-1"]');
    expect(restoredCar?.getAttribute('opacity')).toBeNull();
    expect(restoredCar?.querySelector('[data-car-outline="contrast"]')).not.toBeNull();
    expect(restoredCar?.querySelector('[data-car-badge]')).not.toBeNull();
    expect(restoredCar?.querySelector('circle.svg-pulse')).not.toBeNull();
    expect(restoredCar?.textContent).toContain('Ayrton');
  });

  it('hides the origin car 100% during oil_straighten and restores Derrapagem state on actionId: null', async () => {
    const base = makeRace('racing');
    const race = makeRace({
      cars: base.cars.map((c) =>
        c.pilotId === 'pilot-1' ? { ...c, status: 'oil_spin' as const, gear: 0 } : c,
      ),
    });
    const room = makeRoom(1, race);
    const { container, ws } = mountBoardWithSnapshot(room);

    await waitFor(() => {
      expect(container.querySelector('[data-car-id="pilot-1"]')?.textContent).toContain('ÓLEO');
    });

    act(() => {
      ws.receive({
        type: 'intent',
        pilotId: 'pilot-1',
        actionId: 'oil-straighten-d4',
        preview: {
          type: 'oil_straighten',
          direction: 4,
          from: { q: 5, r: -11 },
          path: [],
          destination: { q: 5, r: -11 },
        },
      });
    });

    await waitFor(() => {
      expect(container.querySelector('g[data-layer="intent-preview"]')).not.toBeNull();
    });

    expect(container.querySelector('[data-car-id="pilot-1"]')).toBeNull();
    expect(container.querySelector('[data-intent-arrow="true"]')).toBeNull();
    expect(container.querySelector('[data-intent-ring="true"]')?.getAttribute('stroke')).toBe('#f59e0b');

    act(() => {
      ws.receive({ type: 'intent', pilotId: 'pilot-1', actionId: null });
    });

    await waitFor(() => {
      expect(container.querySelector('[data-car-id="pilot-1"]')?.textContent).toContain('ÓLEO');
    });
  });

  it('dims the origin car in Brita with directional arrow on gravel_return to self and restores on clear', async () => {
    const base = makeRace('racing');
    const race = makeRace({
      cars: base.cars.map((c) =>
        c.pilotId === 'pilot-1'
          ? { ...c, status: 'gravel' as const, gear: 0, gravelDir: 1 }
          : c,
      ),
    });
    const room = makeRoom(1, race);
    const { container, ws } = mountBoardWithSnapshot(room);

    await waitFor(() => {
      expect(container.querySelector('[data-car-id="pilot-1"]')?.textContent).toContain('BRITA');
    });

    act(() => {
      ws.receive({
        type: 'intent',
        pilotId: 'pilot-1',
        actionId: 'gravel-return-self',
        preview: {
          type: 'gravel_return',
          direction: 3,
          from: { q: 5, r: -11 },
          path: [{ q: 5, r: -11 }],
          destination: { q: 5, r: -11 },
          outcome: 'track',
        },
      });
    });

    await waitFor(() => {
      expect(container.querySelector('g[data-layer="intent-preview"]')).not.toBeNull();
    });

    const dimmedCar = container.querySelector('[data-car-id="pilot-1"]');
    expect(dimmedCar).not.toBeNull();
    expect(Number(dimmedCar?.getAttribute('opacity'))).toBeCloseTo(0.18, 2);
    expect(dimmedCar?.textContent).toBe('');
    expect(container.querySelector('[data-intent-arrow="true"]')).not.toBeNull();

    act(() => {
      ws.receive({ type: 'intent', pilotId: 'pilot-1', actionId: null });
    });

    await waitFor(() => {
      expect(container.querySelector('[data-car-id="pilot-1"]')?.textContent).toContain('BRITA');
    });
  });

  it('dims the origin car in Boxes with purple arrow on pit_request_release and hides origin on step-1 collision', async () => {
    const base = makeRace('racing');
    const pitRace = makeRace({
      cars: base.cars.map((c) =>
        c.pilotId === 'pilot-1'
          ? { ...c, status: 'pit_stopped' as const, gear: 0, q: 2, r: -12 }
          : c,
      ),
    });
    const pitRoom = makeRoom(1, pitRace);
    const { container, ws } = mountBoardWithSnapshot(pitRoom);

    await waitFor(() => {
      expect(container.querySelector('[data-car-id="pilot-1"]')?.textContent).toContain('BOX');
    });

    // Pit release preview
    act(() => {
      ws.receive({
        type: 'intent',
        pilotId: 'pilot-1',
        actionId: 'pit-release-d3',
        preview: {
          type: 'pit_request_release',
          direction: 3,
          from: { q: 2, r: -12 },
          path: [{ q: 1, r: -12 }],
          destination: { q: 1, r: -12 },
          outcome: 'track',
        },
      });
    });

    await waitFor(() => {
      expect(container.querySelector('g[data-layer="intent-preview"]')).not.toBeNull();
    });

    const dimmedPitCar = container.querySelector('[data-car-id="pilot-1"]');
    expect(dimmedPitCar).not.toBeNull();
    expect(Number(dimmedPitCar?.getAttribute('opacity'))).toBeCloseTo(0.18, 2);
    expect(container.querySelector('[data-intent-arrow="true"]')).not.toBeNull();
    expect(container.querySelector('[data-intent-ring="true"]')?.getAttribute('stroke')).toBe('#c084fc');

    // Step-1 collision on same Casa (snapshot to racing, then collision intent)
    const racingRace = makeRace('racing');
    act(() => {
      ws.receive({ type: 'snapshot', room: makeRoom(2, racingRace) });
    });
    await waitFor(() => {
      expect(container.querySelector('[data-car-id="pilot-1"]')?.getAttribute('opacity')).toBeNull();
    });

    act(() => {
      ws.receive({
        type: 'intent',
        pilotId: 'pilot-1',
        actionId: 'move-g1-b0-d3',
        preview: {
          type: 'move',
          gear: 1,
          useBrake: false,
          direction: 3,
          steps: 1,
          from: { q: 5, r: -11 },
          path: [],
          destination: { q: 5, r: -11 },
          outcome: 'collision',
        },
      });
    });

    await waitFor(() => {
      expect(container.querySelector('g[data-layer="intent-preview"]')).not.toBeNull();
    });

    expect(container.querySelector('[data-car-id="pilot-1"]')).toBeNull();
    expect(container.querySelector('[data-intent-arrow="true"]')).toBeNull();
    expect(container.querySelector('[data-intent-ring="true"]')?.getAttribute('stroke')).toBe('#ef4444');

    // Clear intent -> restores car
    act(() => {
      ws.receive({ type: 'intent', pilotId: 'pilot-1', actionId: null });
    });

    await waitFor(() => {
      expect(container.querySelector('[data-car-id="pilot-1"]')).not.toBeNull();
    });
  });

  it('targets the specific pilotId from the intent frame even if another car is marked active', async () => {
    const race = makeRace({ activePilotId: 'pilot-2', activeIndex: 1 });
    const room = makeRoom(1, race);
    const { container, ws } = mountBoardWithSnapshot(room);

    await waitFor(() => {
      expect(container.querySelector('[data-car-id="pilot-1"]')).not.toBeNull();
    });

    act(() => {
      ws.receive({
        type: 'intent',
        pilotId: 'pilot-1',
        actionId: 'move-g1-b0-d3',
        preview: {
          type: 'move',
          gear: 1,
          useBrake: false,
          direction: 3,
          steps: 1,
          from: { q: 5, r: -11 },
          path: [{ q: 4, r: -11 }],
          destination: { q: 4, r: -11 },
          outcome: 'track',
        },
      });
    });

    await waitFor(() => {
      expect(container.querySelector('g[data-layer="intent-preview"]')).not.toBeNull();
    });

    // pilot-1 (the intent owner) is dimmed; pilot-2 (even though activeTurn) stays at 100%
    expect(Number(container.querySelector('[data-car-id="pilot-1"]')?.getAttribute('opacity'))).toBeCloseTo(0.18, 2);
    expect(container.querySelector('[data-car-id="pilot-2"]')?.getAttribute('opacity')).toBeNull();
  });

  it('aligns move preview to 100% for external gravelHex, 44% for internal Muro, and starts gravel_return trail at 100% gravelHex', async () => {
    const base = makeRace('racing');
    const race = makeRace({
      cars: base.cars.map((c) =>
        c.pilotId === 'pilot-1' ? { ...c, q: 4, r: -11, direction: 4, gear: 1 } : c,
      ),
    });
    const { container, ws } = mountBoardWithSnapshot(makeRoom(1, race));
    await waitFor(() => expect(container.querySelector('[data-car-id="pilot-1"]')).not.toBeNull());

    // 1. Entering external Brita -> 100% gravelHex
    const extPx = hexToPixel(4, -12, interlagosTrack.orientation, HEX_R);
    act(() => {
      ws.receive({
        type: 'intent',
        pilotId: 'pilot-1',
        actionId: 'move-g1-b0-d4',
        preview: {
          type: 'move',
          gear: 1,
          useBrake: false,
          direction: 4,
          from: { q: 4, r: -11 },
          path: [{ q: 4, r: -11 }],
          destination: { q: 4, r: -11 },
          outcome: 'gravel',
          gravelExitTo: { q: 4, r: -12 },
        },
      });
    });
    await waitFor(() => expect(container.querySelector('[data-intent-destination="true"]')).not.toBeNull());
    const extM = /translate\(([-\d.]+),([-\d.]+)\)/.exec(
      container.querySelector('[data-intent-destination="true"]')?.getAttribute('transform') ?? '',
    );
    expect(Number(extM![1])).toBeCloseTo(extPx.x, 1);
    expect(Number(extM![2])).toBeCloseTo(extPx.y, 1);

    // 2. Entering internal Muro -> 44% toward playable cell
    const fromWall = hexToPixel(5, -9, interlagosTrack.orientation, HEX_R);
    const toPit = hexToPixel(5, -8, interlagosTrack.orientation, HEX_R);
    const wallX = fromWall.x + (toPit.x - fromWall.x) * INTERNAL_WALL_GRAVEL_RATIO;
    const wallY = fromWall.y + (toPit.y - fromWall.y) * INTERNAL_WALL_GRAVEL_RATIO;
    act(() => {
      ws.receive({
        type: 'intent',
        pilotId: 'pilot-1',
        actionId: 'move-g1-b0-d1',
        preview: {
          type: 'move',
          gear: 1,
          useBrake: false,
          direction: 1,
          from: { q: 5, r: -9 },
          path: [{ q: 5, r: -9 }],
          destination: { q: 5, r: -9 },
          outcome: 'gravel',
          gravelExitTo: { q: 5, r: -8 },
        },
      });
    });
    await waitFor(() => {
      const m = /translate\(([-\d.]+),([-\d.]+)\)/.exec(
        container.querySelector('[data-intent-destination="true"]')?.getAttribute('transform') ?? '',
      );
      expect(Number(m![1])).toBeCloseTo(wallX, 1);
      expect(Number(m![2])).toBeCloseTo(wallY, 1);
    });

    // 3. Returning from external gravelHex -> trail originates at 100% gravelHex
    const gravelRace = makeRace({
      cars: base.cars.map((c) =>
        c.pilotId === 'pilot-1'
          ? { ...c, q: 4, r: -11, direction: 4, gear: 0, status: 'gravel' as const, gravelExitHex: { q: 4, r: -11 }, gravelHex: { q: 4, r: -12 }, gravelDir: 4 }
          : c,
      ),
    });
    act(() => {
      ws.receive({ type: 'snapshot', room: makeRoom(2, gravelRace) });
    });
    await waitFor(() => expect(container.querySelector('[data-gravel-hex="4,-12"]')).not.toBeNull());
    act(() => {
      ws.receive({
        type: 'intent',
        pilotId: 'pilot-1',
        actionId: 'gravel-return-self',
        preview: {
          type: 'gravel_return',
          direction: 3,
          from: { q: 4, r: -11 },
          path: [{ q: 4, r: -11 }],
          destination: { q: 4, r: -11 },
          outcome: 'track',
        },
      });
    });
    await waitFor(() => expect(container.querySelector('polyline.svg-march')).not.toBeNull());
    const firstPt = (container.querySelector('polyline.svg-march')?.getAttribute('points') ?? '')
      .trim()
      .split(/\s+/)[0]
      .split(',')
      .map(Number);
    expect(firstPt[0]).toBeCloseTo(extPx.x, 1);
    expect(firstPt[1]).toBeCloseTo(extPx.y, 1);
  });
});

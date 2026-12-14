import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { act, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { BoardApp } from '../board/BoardApp';
import type { AudioCue, AudioCueOptions, BoardAudio, MusicMode } from '../board/boardAudio';
import { HEX_R, hexToPixel } from '../board/hex';
import { CockpitClient } from '../shared/client';
import type {
  RaceView,
  RoomSnapshot,
  ServerInfo,
  TrackDefinition,
  WsServerFrame,
} from '../shared/protocol';

const repoRoot = resolve(__dirname, '..', '..', '..');
const interlagosTrack = JSON.parse(
  readFileSync(resolve(repoRoot, 'tracks', 'interlagos.track.json'), 'utf8'),
) as TrackDefinition;

class MockWS {
  static instances: MockWS[] = [];
  readyState = 0;
  onopen: (() => void) | null = null;
  onmessage: ((ev: { data: string }) => void) | null = null;
  onclose: ((ev: { code: number }) => void) | null = null;
  onerror: (() => void) | null = null;

  constructor(_url: string) {
    MockWS.instances.push(this);
  }

  open() {
    this.readyState = 1;
    this.onopen?.();
  }

  receive(frame: WsServerFrame) {
    this.onmessage?.({ data: JSON.stringify(frame) });
  }

  send(_data: string) {}

  close() {
    this.readyState = 3;
    this.onclose?.({ code: 1000 });
  }
}

function makeInfo(): ServerInfo {
  return {
    app: 'cockpit-digital',
    version: '0.1.0',
    protocolVersion: 1,
    lanUrls: ['http://192.168.1.25:8080'],
    playUrl: 'http://192.168.1.25:8080/play',
    activeIp: '192.168.1.25',
    port: 8080,
    offline: false,
    isLoopback: false,
    uiSlots: { board: 'official', controller: 'official' },
  };
}

function makeRace(overrides: Partial<RaceView> = {}): RaceView {
  return {
    phase: 'racing',
    subphase: '',
    round: 1,
    turnOrder: ['pilot-1', 'pilot-2'],
    activeIndex: 0,
    activePilotId: 'pilot-1',
    leaderLap: 1,
    restartCount: 0,
    restartWindowOpen: false,
    weather: {
      sunCount: 6,
      rainCount: 6,
      sunPct: 50,
      rainPct: 50,
      currentWeather: 'sun',
      activeWeatherPoint: 1,
      triggerLap: 1,
    },
    cars: [
      {
        pilotId: 'pilot-1',
        name: 'Ayrton',
        color: 'yellow',
        gridPosition: 1,
        position: 1,
        q: 5,
        r: -11,
        direction: 3,
        gear: 3,
        vl: 6,
        limiterGear: null,
        tireMismatch: false,
        status: 'racing',
        tireType: 'slick',
        wear: { suspension: 0, tires: 0, spoiler: 0, brakes: 0 },
        reserveCar: true,
        lap: 1,
        started: true,
        progress: 0.2,
      },
      {
        pilotId: 'pilot-2',
        name: 'Alain',
        color: 'red',
        gridPosition: 2,
        position: 2,
        q: 6,
        r: -9,
        direction: 3,
        gear: 2,
        vl: 6,
        limiterGear: null,
        tireMismatch: false,
        status: 'racing',
        tireType: 'slick',
        wear: { suspension: 0, tires: 0, spoiler: 0, brakes: 0 },
        reserveCar: true,
        lap: 1,
        started: true,
        progress: 0.1,
      },
    ],
    standings: [
      { position: 1, pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', gridPosition: 1, lap: 1, status: 'racing' },
      { position: 2, pilotId: 'pilot-2', name: 'Alain', color: 'red', gridPosition: 2, lap: 1, status: 'racing' },
    ],
    ...overrides,
  };
}

function makeRoom(seq = 1, race: RaceView = makeRace()): RoomSnapshot {
  return {
    protocolVersion: 1,
    seq,
    phase: race.phase,
    trackId: 'interlagos-f1',
    trackName: 'Interlagos (Grow F-1)',
    trackHash: 'a'.repeat(64),
    settings: {
      totalLaps: 7,
      weatherDeck: { sun: 6, rain: 6 },
      maxTurnAngleDeg: 60,
      turnOrder: 'fixed',
      finishRule: 'all_finish',
    },
    pilots: [
      { id: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true, seatClaimed: true },
      { id: 'pilot-2', name: 'Alain', color: 'red', connected: true, seatClaimed: true },
    ],
    race,
  };
}

interface CueCall {
  cue: AudioCue;
  options?: AudioCueOptions;
}

function makeFakeAudio(): BoardAudio & { cueCalls: CueCall[] } {
  const cueCalls: CueCall[] = [];
  return {
    cueCalls,
    playCue: vi.fn((cue: AudioCue, options?: AudioCueOptions) => {
      cueCalls.push(options ? { cue, options } : { cue });
    }),
    setMusicMode: vi.fn((_mode: MusicMode) => {}),
    setMusicEnabled: vi.fn((_enabled: boolean) => {}),
    setSfxEnabled: vi.fn((_enabled: boolean) => {}),
    unlock: vi.fn(),
    dispose: vi.fn(),
  };
}

function parseCarTranslate(container: HTMLElement, pilotId: string): { x: number; y: number } {
  const el = container.querySelector(`[data-car-id="${pilotId}"]`);
  if (!el) throw new Error(`Car SVG element not found for ${pilotId}`);
  const transform = el.getAttribute('transform') ?? '';
  const match = /translate\(([-\d.]+),([-\d.]+)\)/.exec(transform);
  if (!match) throw new Error(`Unexpected transform on ${pilotId}: "${transform}"`);
  return { x: Number(match[1]), y: Number(match[2]) };
}

async function setupBoard(initialRoom = makeRoom(1)) {
  const fetchImpl = vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input);
    if (url.endsWith('/api/v1/info')) {
      return new Response(JSON.stringify(makeInfo()), { status: 200 });
    }
    if (url.endsWith('/api/v1/track')) {
      return new Response(
        JSON.stringify({ trackHash: 'a'.repeat(64), track: interlagosTrack }),
        { status: 200 },
      );
    }
    return new Response(JSON.stringify(initialRoom), { status: 200 });
  });

  const client = new CockpitClient({ fetchImpl: fetchImpl as unknown as typeof fetch });
  const fakeAudio = makeFakeAudio();
  const rendered = render(
    <BoardApp
      client={client}
      wsUrl="ws://192.168.1.25:8080/ws/v1"
      webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      audio={fakeAudio}
    />,
  );

  // Flush initial fetchInfo / fetchRoom / fetchTrack promises under fake timers.
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
  });

  const ws = MockWS.instances[0];
  expect(ws).toBeDefined();
  act(() => {
    ws.open();
    ws.receive({ type: 'snapshot', room: initialRoom });
  });

  return { ...rendered, ws, fakeAudio };
}

describe('BoardApp — deslizamento do carro e coreografia dos lances (#54)', () => {
  beforeEach(() => {
    MockWS.instances = [];
    window.localStorage.clear();
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it('slides car smoothly through intermediate Casas (~150ms/Casa) and defers eventBanner until arrival', async () => {
    const { container, ws, fakeAudio, unmount } = await setupBoard();

    const startPx = hexToPixel(5, -11, interlagosTrack.orientation, HEX_R);
    const endPx = hexToPixel(2, -11, interlagosTrack.orientation, HEX_R);
    expect(parseCarTranslate(container, 'pilot-1').x).toBeCloseTo(startPx.x, 0);

    const movedRace = makeRace({
      activeIndex: 1,
      activePilotId: 'pilot-2',
      cars: makeRace().cars.map((c) =>
        c.pilotId === 'pilot-1' ? { ...c, q: 2, r: -11, direction: 3, gear: 3 } : c,
      ),
    });

    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: makeRoom(2, movedRace),
        events: [
          {
            type: 'car_moved',
            pilotId: 'pilot-1',
            gear: 3,
            useBrake: false,
            direction: 3,
            steps: 3,
            from: { q: 5, r: -11 },
            to: { q: 2, r: -11 },
            path: [{ q: 4, r: -11 }, { q: 3, r: -11 }, { q: 2, r: -11 }],
            outcome: 'track',
          },
          {
            type: 'weather_routine',
            weather: 'rain',
            activeWeatherPoint: 2,
            triggerLap: 1,
            sunCount: 5,
            rainCount: 6,
          },
        ],
      });
    });

    // At t = 0: engine cue fired, car is still at start, banner deferred.
    expect(fakeAudio.cueCalls).toEqual([{ cue: 'engine', options: { intensity: 0.5 } }]);
    expect(parseCarTranslate(container, 'pilot-1').x).toBeCloseTo(startPx.x, 0);
    expect(screen.queryByRole('status')).not.toBeInTheDocument();

    // Advance 150ms (1/3 of 450ms): car is mid-slide between start and end, banner still hidden.
    act(() => {
      vi.advanceTimersByTime(150);
    });
    const pos150 = parseCarTranslate(container, 'pilot-1');
    expect(pos150.x).toBeLessThan(startPx.x - 1);
    expect(pos150.x).toBeGreaterThan(endPx.x + 1);
    expect(screen.queryByRole('status')).not.toBeInTheDocument();

    // Advance another 150ms (300ms total): car moved further toward destination, still mid-slide.
    act(() => {
      vi.advanceTimersByTime(150);
    });
    const pos300 = parseCarTranslate(container, 'pilot-1');
    expect(pos300.x).toBeLessThan(pos150.x - 1);
    expect(pos300.x).toBeGreaterThan(endPx.x + 1);
    expect(screen.queryByRole('status')).not.toBeInTheDocument();

    // Advance remaining 150ms (450ms total): car arrives at destination and banner appears.
    act(() => {
      vi.advanceTimersByTime(150);
    });
    const posEnd = parseCarTranslate(container, 'pilot-1');
    expect(posEnd.x).toBeCloseTo(endPx.x, 0);
    expect(posEnd.y).toBeCloseTo(endPx.y, 0);
    const banner = screen.getByRole('status');
    expect(banner).toHaveTextContent(/Rotina Meteorológica/i);

    unmount();
  });

  it('plays engine and brake at t=0 and defers collision cue until slide arrival', async () => {
    const { ws, fakeAudio, unmount } = await setupBoard();

    const collisionRace = makeRace({
      cars: makeRace().cars.map((c) =>
        c.pilotId === 'pilot-1' ? { ...c, q: 3, r: -11, direction: 3, gear: 4 } : c,
      ),
    });

    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: makeRoom(2, collisionRace),
        events: [
          {
            type: 'car_moved',
            pilotId: 'pilot-1',
            gear: 4,
            useBrake: true,
            direction: 3,
            steps: 2,
            from: { q: 5, r: -11 },
            to: { q: 3, r: -11 },
            path: [{ q: 4, r: -11 }, { q: 3, r: -11 }],
            outcome: 'collision',
          },
          {
            type: 'collision',
            pilotId: 'pilot-1',
            targetPilotId: 'pilot-2',
            highSpeed: true,
            triggeredRestart: false,
          },
        ],
      });
    });

    // At t = 0: engine + brake only, collision NOT fired yet.
    expect(fakeAudio.cueCalls).toEqual([
      { cue: 'engine', options: { intensity: 4 / 6 } },
      { cue: 'brake' },
    ]);

    // Mid-slide (150ms of 300ms): collision still deferred.
    act(() => {
      vi.advanceTimersByTime(150);
    });
    expect(fakeAudio.cueCalls).toHaveLength(2);

    // Arrival (300ms): collision fires after engine + brake.
    act(() => {
      vi.advanceTimersByTime(150);
    });
    expect(fakeAudio.cueCalls).toEqual([
      { cue: 'engine', options: { intensity: 4 / 6 } },
      { cue: 'brake' },
      { cue: 'collision', options: { variant: 'high' } },
    ]);
    expect(screen.getByRole('status')).toHaveTextContent(/Colisão/i);

    unmount();
  });

  it('fires lap_complete mid-slide when crossing finishEdges before arrival, then plays remaining cues on arrival', async () => {
    const startRace = makeRace({
      cars: makeRace().cars.map((c) =>
        c.pilotId === 'pilot-1' ? { ...c, q: 6, r: -11, direction: 3, gear: 3 } : c,
      ),
    });
    const { ws, fakeAudio, unmount } = await setupBoard(makeRoom(1, startRace));

    const finishRace = makeRace({
      cars: makeRace().cars.map((c) =>
        c.pilotId === 'pilot-1'
          ? { ...c, q: 3, r: -11, direction: 3, gear: 0, status: 'gravel', lap: 2 }
          : c,
      ),
    });

    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: makeRoom(2, finishRace),
        events: [
          {
            type: 'car_moved',
            pilotId: 'pilot-1',
            gear: 3,
            useBrake: false,
            direction: 3,
            steps: 3,
            from: { q: 6, r: -11 },
            to: { q: 3, r: -11 },
            path: [{ q: 5, r: -11 }, { q: 4, r: -11 }, { q: 3, r: -11 }],
            outcome: 'gravel',
          },
          {
            type: 'lap_completed',
            pilotId: 'pilot-1',
            lap: 2,
            totalLaps: 7,
            tiresWearDelta: 0,
            finishedRace: false,
          },
          {
            type: 'gravel_trap',
            pilotId: 'pilot-1',
            highSpeed: false,
            gravelExitHex: { q: 3, r: -11 },
            gravelDir: 3,
          },
        ],
      });
    });

    // t = 0: only engine plays.
    expect(fakeAudio.cueCalls).toEqual([{ cue: 'engine', options: { intensity: 0.5 } }]);

    // t = 120ms (just before crossing edge (6,-11)->(5,-11) at ~130ms): lap_complete not yet fired.
    act(() => {
      vi.advanceTimersByTime(120);
    });
    expect(fakeAudio.cueCalls).toHaveLength(1);

    // t = 140ms (crossed Linha de Chegada mid-slide, well before 450ms arrival): lap_complete fires!
    act(() => {
      vi.advanceTimersByTime(20);
    });
    expect(fakeAudio.cueCalls).toEqual([
      { cue: 'engine', options: { intensity: 0.5 } },
      { cue: 'lap_complete' },
    ]);
    expect(screen.queryByRole('status')).not.toBeInTheDocument();

    // t = 450ms (arrival): gravel plays and banner appears; lap_complete is NOT duplicated.
    act(() => {
      vi.advanceTimersByTime(310);
    });
    expect(fakeAudio.cueCalls).toEqual([
      { cue: 'engine', options: { intensity: 0.5 } },
      { cue: 'lap_complete' },
      { cue: 'gravel' },
    ]);
    expect(screen.getByRole('status')).toHaveTextContent(/Brita/i);

    unmount();
  });

  it('commits interrupted sequence final car position and banner immediately when a second state_update arrives mid-slide', async () => {
    const { container, ws, fakeAudio, unmount } = await setupBoard();

    const p1EndPx = hexToPixel(2, -11, interlagosTrack.orientation, HEX_R);
    const p2StartPx = hexToPixel(6, -9, interlagosTrack.orientation, HEX_R);
    const p2EndPx = hexToPixel(4, -9, interlagosTrack.orientation, HEX_R);

    const raceAfterP1 = makeRace({
      activeIndex: 1,
      activePilotId: 'pilot-2',
      cars: makeRace().cars.map((c) =>
        c.pilotId === 'pilot-1' ? { ...c, q: 2, r: -11, direction: 3, gear: 0, status: 'oil_spin' } : c,
      ),
    });

    // Sequence 1: pilot-1 moves 3 steps (450ms) and spins on oil.
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: makeRoom(2, raceAfterP1),
        events: [
          {
            type: 'car_moved',
            pilotId: 'pilot-1',
            gear: 3,
            useBrake: false,
            direction: 3,
            steps: 3,
            from: { q: 5, r: -11 },
            to: { q: 2, r: -11 },
            path: [{ q: 4, r: -11 }, { q: 3, r: -11 }, { q: 2, r: -11 }],
            outcome: 'oil',
          },
          {
            type: 'oil_spin',
            pilotId: 'pilot-1',
            to: { q: 2, r: -11 },
          },
        ],
      });
    });

    // Advance 150ms (mid-slide): pilot-1 is not yet at destination, banner not yet shown.
    act(() => {
      vi.advanceTimersByTime(150);
    });
    expect(parseCarTranslate(container, 'pilot-1').x).toBeGreaterThan(p1EndPx.x + 1);
    expect(screen.queryByRole('status')).not.toBeInTheDocument();

    // Sequence 2 arrives mid-slide: pilot-2 moves 2 steps (300ms).
    const raceAfterP2 = makeRace({
      activeIndex: 0,
      activePilotId: 'pilot-1',
      cars: [
        raceAfterP1.cars[0],
        { ...raceAfterP1.cars[1], q: 4, r: -9, direction: 3, gear: 2 },
      ],
    });

    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 3,
        room: makeRoom(3, raceAfterP2),
        events: [
          {
            type: 'car_moved',
            pilotId: 'pilot-2',
            gear: 2,
            useBrake: false,
            direction: 3,
            steps: 2,
            from: { q: 6, r: -9 },
            to: { q: 4, r: -9 },
            path: [{ q: 5, r: -9 }, { q: 4, r: -9 }],
            outcome: 'track',
          },
        ],
      });
    });

    // Immediately (0ms after seq 3): pilot-1 committed to final position & oil_spin banner, pilot-2 starts at origin.
    expect(parseCarTranslate(container, 'pilot-1').x).toBeCloseTo(p1EndPx.x, 0);
    expect(parseCarTranslate(container, 'pilot-1').y).toBeCloseTo(p1EndPx.y, 0);
    expect(container.querySelector('[data-car-id="pilot-1"]')).toHaveAttribute('data-car-status', 'oil_spin');
    expect(screen.getByRole('status')).toHaveTextContent(/Derrapagem/i);

    expect(parseCarTranslate(container, 'pilot-2').x).toBeCloseTo(p2StartPx.x, 0);
    expect(fakeAudio.cueCalls).toEqual([
      { cue: 'engine', options: { intensity: 3 / 6 } },
      { cue: 'engine', options: { intensity: 2 / 6 } },
    ]);

    // Advance 300ms: pilot-2 finishes slide at destination.
    act(() => {
      vi.advanceTimersByTime(300);
    });
    expect(parseCarTranslate(container, 'pilot-2').x).toBeCloseTo(p2EndPx.x, 0);
    expect(parseCarTranslate(container, 'pilot-2').y).toBeCloseTo(p2EndPx.y, 0);

    unmount();
  });

  it('applies snapshot, resync, undo_applied, save_loaded, and empty-path car_moved immediately with zero slide animation', async () => {
    const { container, ws, fakeAudio, unmount } = await setupBoard();

    const px = (q: number, r: number) => hexToPixel(q, r, interlagosTrack.orientation, HEX_R);

    // 1. undo_applied (even if events also contain car_moved) cancels active slide and applies immediately (0ms).
    const movedRace = makeRace({
      cars: makeRace().cars.map((c) =>
        c.pilotId === 'pilot-1' ? { ...c, q: 2, r: -11, gear: 3 } : c,
      ),
    });
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: makeRoom(2, movedRace),
        events: [
          {
            type: 'car_moved',
            pilotId: 'pilot-1',
            gear: 3,
            direction: 3,
            steps: 3,
            from: { q: 5, r: -11 },
            to: { q: 2, r: -11 },
            path: [{ q: 4, r: -11 }, { q: 3, r: -11 }, { q: 2, r: -11 }],
            outcome: 'track',
          },
        ],
      });
      vi.advanceTimersByTime(100);
    });

    const undoRace = makeRace({
      cars: makeRace().cars.map((c) =>
        c.pilotId === 'pilot-1' ? { ...c, q: 5, r: -11, gear: 1 } : c,
      ),
    });
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 3,
        room: makeRoom(3, undoRace),
        events: [
          {
            type: 'car_moved',
            pilotId: 'pilot-1',
            gear: 4,
            direction: 3,
            steps: 4,
            from: { q: 5, r: -11 },
            to: { q: 1, r: -11 },
            path: [{ q: 4, r: -11 }, { q: 3, r: -11 }, { q: 2, r: -11 }, { q: 1, r: -11 }],
            outcome: 'track',
          },
          {
            type: 'undo_applied',
            revertedSeq: 2,
            undoDepth: 0,
            revertedEventsCount: 1,
          },
        ],
      });
    });

    expect(parseCarTranslate(container, 'pilot-1').x).toBeCloseTo(px(5, -11).x, 0);
    expect(screen.getByRole('status')).toHaveTextContent(/Desfazer/i);
    // Only the initial seq 2 engine cue fired; undo_applied produced zero cues.
    expect(fakeAudio.cueCalls).toHaveLength(1);

    // 2. save_loaded applies immediately with zero cues and no slide.
    const saveRace = makeRace({
      cars: makeRace().cars.map((c) =>
        c.pilotId === 'pilot-1' ? { ...c, q: 3, r: -11 } : c,
      ),
    });
    const saveRoom: RoomSnapshot = { ...makeRoom(4, saveRace), phase: 'seat_claim' };
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 4,
        room: saveRoom,
        events: [
          {
            type: 'save_loaded',
            phase: 'seat_claim',
            trackId: 'interlagos-f1',
            trackName: 'Interlagos (Grow F-1)',
          },
        ],
      });
    });
    expect(parseCarTranslate(container, 'pilot-1').x).toBeCloseTo(px(3, -11).x, 0);
    expect(screen.getByRole('status')).toHaveTextContent(/Arquivo de Partida carregado/i);
    expect(fakeAudio.cueCalls).toHaveLength(1);

    // 3. snapshot updates immediately with zero cues.
    const snapRace = makeRace({
      cars: makeRace().cars.map((c) =>
        c.pilotId === 'pilot-1' ? { ...c, q: 4, r: -11 } : c,
      ),
    });
    act(() => {
      ws.receive({ type: 'snapshot', room: makeRoom(5, snapRace) });
    });
    expect(parseCarTranslate(container, 'pilot-1').x).toBeCloseTo(px(4, -11).x, 0);
    expect(fakeAudio.cueCalls).toHaveLength(1);

    // 4. resync updates immediately with zero cues.
    const resyncRace = makeRace({
      cars: makeRace().cars.map((c) =>
        c.pilotId === 'pilot-1' ? { ...c, q: 6, r: -11 } : c,
      ),
    });
    act(() => {
      ws.receive({
        type: 'resync',
        currentSeq: 6,
        oldestSeq: 1,
        truncated: false,
        transitions: [],
        room: makeRoom(6, resyncRace),
      });
    });
    expect(parseCarTranslate(container, 'pilot-1').x).toBeCloseTo(px(6, -11).x, 0);
    expect(fakeAudio.cueCalls).toHaveLength(1);

    // 5. car_moved with empty path applies immediately (0ms delay).
    const pmRace = makeRace({
      cars: makeRace().cars.map((c) =>
        c.pilotId === 'pilot-1' ? { ...c, q: 5, r: -11, gear: 0 } : c,
      ),
    });
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 7,
        room: makeRoom(7, pmRace),
        events: [
          {
            type: 'car_moved',
            pilotId: 'pilot-1',
            gear: 0,
            direction: 3,
            steps: 0,
            from: { q: 6, r: -11 },
            to: { q: 5, r: -11 },
            path: [],
            outcome: 'track',
          },
        ],
      });
    });
    expect(parseCarTranslate(container, 'pilot-1').x).toBeCloseTo(px(5, -11).x, 0);

    unmount();
  });

  it('falls back to arrival for lap_complete when path does not match finishEdges, and cleans up timers on unmount', async () => {
    const { ws, fakeAudio, unmount } = await setupBoard();

    const movedRace = makeRace({
      cars: makeRace().cars.map((c) =>
        c.pilotId === 'pilot-1' ? { ...c, q: 3, r: -11, gear: 2, lap: 2 } : c,
      ),
    });

    // Move along (5,-11) -> (4,-11) -> (3,-11) which does NOT cross finishEdges.
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: makeRoom(2, movedRace),
        events: [
          {
            type: 'car_moved',
            pilotId: 'pilot-1',
            gear: 2,
            direction: 3,
            steps: 2,
            from: { q: 5, r: -11 },
            to: { q: 3, r: -11 },
            path: [{ q: 4, r: -11 }, { q: 3, r: -11 }],
            outcome: 'track',
          },
          {
            type: 'lap_completed',
            pilotId: 'pilot-1',
            lap: 2,
            totalLaps: 7,
            tiresWearDelta: 0,
            finishedRace: false,
          },
        ],
      });
    });

    act(() => {
      vi.advanceTimersByTime(150);
    });
    // Mid-slide: lap_complete did NOT fire early.
    expect(fakeAudio.cueCalls).toEqual([{ cue: 'engine', options: { intensity: 2 / 6 } }]);

    // Arrival (300ms): lap_complete fires on arrival.
    act(() => {
      vi.advanceTimersByTime(150);
    });
    expect(fakeAudio.cueCalls).toEqual([
      { cue: 'engine', options: { intensity: 2 / 6 } },
      { cue: 'lap_complete' },
    ]);

    // Start another slide with collision, then unmount mid-slide: delayed collision must NEVER fire.
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 3,
        room: makeRoom(3, movedRace),
        events: [
          {
            type: 'car_moved',
            pilotId: 'pilot-2',
            gear: 3,
            direction: 3,
            steps: 2,
            from: { q: 6, r: -9 },
            to: { q: 4, r: -9 },
            path: [{ q: 5, r: -9 }, { q: 4, r: -9 }],
            outcome: 'collision',
          },
          {
            type: 'collision',
            pilotId: 'pilot-2',
            targetPilotId: 'pilot-1',
            highSpeed: false,
            triggeredRestart: false,
          },
        ],
      });
    });
    expect(fakeAudio.cueCalls).toHaveLength(3);

    unmount();
    act(() => {
      vi.advanceTimersByTime(1000);
    });
    expect(fakeAudio.cueCalls).toHaveLength(3);
  });
});

describe('BoardApp — tremor de colisão e prefers-reduced-motion (#55)', () => {
  let originalMatchMedia: typeof window.matchMedia | undefined;

  beforeEach(() => {
    MockWS.instances = [];
    window.localStorage.clear();
    originalMatchMedia = window.matchMedia;
    vi.useFakeTimers();
  });

  afterEach(() => {
    if (originalMatchMedia === undefined) {
      delete (window as { matchMedia?: typeof window.matchMedia }).matchMedia;
    } else {
      Object.defineProperty(window, 'matchMedia', {
        configurable: true,
        writable: true,
        value: originalMatchMedia,
      });
    }
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it('triggers collision shake on slide arrival and clears it after the shake duration', async () => {
    const { container, ws, unmount } = await setupBoard();

    expect(container.querySelector('[data-board-shake="true"]')).toBeNull();

    const collisionRace = makeRace({
      cars: makeRace().cars.map((c) =>
        c.pilotId === 'pilot-1' ? { ...c, q: 3, r: -11, direction: 3, gear: 4 } : c,
      ),
    });

    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: makeRoom(2, collisionRace),
        events: [
          {
            type: 'car_moved',
            pilotId: 'pilot-1',
            gear: 4,
            useBrake: false,
            direction: 3,
            steps: 2,
            from: { q: 5, r: -11 },
            to: { q: 3, r: -11 },
            path: [{ q: 4, r: -11 }, { q: 3, r: -11 }],
            outcome: 'collision',
          },
          {
            type: 'collision',
            pilotId: 'pilot-1',
            targetPilotId: 'pilot-2',
            highSpeed: true,
            triggeredRestart: false,
          },
        ],
      });
    });

    // At t = 0 and mid-slide (150ms): no shake yet.
    expect(container.querySelector('[data-board-shake="true"]')).toBeNull();
    act(() => {
      vi.advanceTimersByTime(150);
    });
    expect(container.querySelector('[data-board-shake="true"]')).toBeNull();

    // Upon arrival / collision impact (300ms): shake activates on Tabuleiro stage.
    act(() => {
      vi.advanceTimersByTime(150);
    });
    const shakeEl = container.querySelector('[data-board-shake="true"]');
    expect(shakeEl).not.toBeNull();
    expect(shakeEl).toHaveClass('board-shake');

    // Automatically clears after short shake duration (~380ms).
    act(() => {
      vi.advanceTimersByTime(400);
    });
    expect(container.querySelector('[data-board-shake="true"]')).toBeNull();
    expect(shakeEl).not.toHaveClass('board-shake');

    unmount();
  });

  it('triggers collision shake immediately when live collision has no car_moved slide and clears after duration', async () => {
    const { container, ws, unmount } = await setupBoard();

    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: makeRoom(2),
        events: [
          {
            type: 'collision',
            pilotId: 'pilot-1',
            targetPilotId: 'pilot-2',
            highSpeed: false,
            triggeredRestart: false,
          },
        ],
      });
    });

    const shakeEl = container.querySelector('[data-board-shake="true"]');
    expect(shakeEl).not.toBeNull();
    expect(shakeEl).toHaveClass('board-shake');

    act(() => {
      vi.advanceTimersByTime(400);
    });
    expect(container.querySelector('[data-board-shake="true"]')).toBeNull();

    unmount();
  });

  it('never triggers shake on snapshot, resync, undo_applied, or save_loaded and clears active shake', async () => {
    const { container, ws, unmount } = await setupBoard();

    // Start an active collision shake.
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: makeRoom(2),
        events: [
          {
            type: 'collision',
            pilotId: 'pilot-1',
            targetPilotId: 'pilot-2',
            highSpeed: false,
            triggeredRestart: false,
          },
        ],
      });
    });
    expect(container.querySelector('[data-board-shake="true"]')).not.toBeNull();

    // snapshot clears active shake immediately.
    act(() => {
      ws.receive({ type: 'snapshot', room: makeRoom(3) });
    });
    expect(container.querySelector('[data-board-shake="true"]')).toBeNull();

    // Trigger shake again, then resync with collision transition clears it and does not re-trigger.
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 4,
        room: makeRoom(4),
        events: [
          {
            type: 'collision',
            pilotId: 'pilot-1',
            targetPilotId: 'pilot-2',
            highSpeed: true,
            triggeredRestart: false,
          },
        ],
      });
    });
    expect(container.querySelector('[data-board-shake="true"]')).not.toBeNull();

    act(() => {
      ws.receive({
        type: 'resync',
        currentSeq: 5,
        oldestSeq: 1,
        truncated: false,
        transitions: [
          {
            seq: 5,
            events: [
              {
                type: 'collision',
                pilotId: 'pilot-1',
                targetPilotId: 'pilot-2',
                highSpeed: true,
                triggeredRestart: false,
              },
            ],
          },
        ],
        room: makeRoom(5),
      });
    });
    expect(container.querySelector('[data-board-shake="true"]')).toBeNull();

    // Trigger shake again, then undo_applied (even with collision in events) clears it and never triggers shake.
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 6,
        room: makeRoom(6),
        events: [
          {
            type: 'collision',
            pilotId: 'pilot-1',
            targetPilotId: 'pilot-2',
            highSpeed: false,
            triggeredRestart: false,
          },
        ],
      });
    });
    expect(container.querySelector('[data-board-shake="true"]')).not.toBeNull();

    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 7,
        room: makeRoom(7),
        events: [
          {
            type: 'collision',
            pilotId: 'pilot-1',
            targetPilotId: 'pilot-2',
            highSpeed: false,
            triggeredRestart: false,
          },
          {
            type: 'undo_applied',
            revertedSeq: 6,
            undoDepth: 0,
            revertedEventsCount: 1,
          },
        ],
      });
    });
    expect(container.querySelector('[data-board-shake="true"]')).toBeNull();

    // save_loaded with collision in events never triggers shake.
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 8,
        room: { ...makeRoom(8), phase: 'seat_claim' },
        events: [
          {
            type: 'collision',
            pilotId: 'pilot-1',
            targetPilotId: 'pilot-2',
            highSpeed: false,
            triggeredRestart: false,
          },
          {
            type: 'save_loaded',
            phase: 'seat_claim',
            trackId: 'interlagos-f1',
            trackName: 'Interlagos (Grow F-1)',
          },
        ],
      });
    });
    expect(container.querySelector('[data-board-shake="true"]')).toBeNull();

    unmount();
  });

  it('skips car slide and screen shake under prefers-reduced-motion: reduce while playing all audio cues in order', async () => {
    let reduceMotion = true;
    Object.defineProperty(window, 'matchMedia', {
      configurable: true,
      writable: true,
      value: vi.fn((query: string) => ({
        matches: query === '(prefers-reduced-motion: reduce)' ? reduceMotion : false,
        media: query,
        onchange: null,
        addListener: vi.fn(),
        removeListener: vi.fn(),
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
        dispatchEvent: vi.fn(),
      })),
    });

    const { container, ws, fakeAudio, unmount } = await setupBoard();
    const endPx = hexToPixel(2, -11, interlagosTrack.orientation, HEX_R);

    const movedCollisionRace = makeRace({
      cars: makeRace().cars.map((c) =>
        c.pilotId === 'pilot-1' ? { ...c, q: 2, r: -11, direction: 3, gear: 3, lap: 2 } : c,
      ),
    });

    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: makeRoom(2, movedCollisionRace),
        events: [
          {
            type: 'car_moved',
            pilotId: 'pilot-1',
            gear: 3,
            useBrake: true,
            direction: 3,
            steps: 3,
            from: { q: 5, r: -11 },
            to: { q: 2, r: -11 },
            path: [{ q: 4, r: -11 }, { q: 3, r: -11 }, { q: 2, r: -11 }],
            outcome: 'collision',
          },
          {
            type: 'lap_completed',
            pilotId: 'pilot-1',
            lap: 2,
            totalLaps: 7,
            tiresWearDelta: 0,
            finishedRace: false,
          },
          {
            type: 'collision',
            pilotId: 'pilot-1',
            targetPilotId: 'pilot-2',
            highSpeed: true,
            triggeredRestart: false,
          },
        ],
      });
    });

    // At t = 0: destination applied immediately (no slide), zero shake, banner shown, all cues played in order.
    const posImmediate = parseCarTranslate(container, 'pilot-1');
    expect(posImmediate.x).toBeCloseTo(endPx.x, 0);
    expect(posImmediate.y).toBeCloseTo(endPx.y, 0);
    expect(container.querySelector('[data-board-shake="true"]')).toBeNull();
    expect(screen.getByRole('status')).toHaveTextContent(/Colisão/i);
    expect(fakeAudio.cueCalls).toEqual([
      { cue: 'engine', options: { intensity: 0.5 } },
      { cue: 'brake' },
      { cue: 'lap_complete' },
      { cue: 'collision', options: { variant: 'high' } },
    ]);

    // Collision without car_moved under reduced motion: also zero shake, cue still plays.
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 3,
        room: makeRoom(3, movedCollisionRace),
        events: [
          {
            type: 'collision',
            pilotId: 'pilot-2',
            targetPilotId: 'pilot-1',
            highSpeed: false,
            triggeredRestart: false,
          },
        ],
      });
    });
    expect(container.querySelector('[data-board-shake="true"]')).toBeNull();
    expect(fakeAudio.cueCalls).toHaveLength(5);
    expect(fakeAudio.cueCalls[4]).toEqual({ cue: 'collision', options: { variant: 'low' } });

    // Dynamic check: if user disables reduced motion mid-session, subsequent collision shakes normally.
    reduceMotion = false;
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 4,
        room: makeRoom(4, movedCollisionRace),
        events: [
          {
            type: 'collision',
            pilotId: 'pilot-1',
            targetPilotId: 'pilot-2',
            highSpeed: false,
            triggeredRestart: false,
          },
        ],
      });
    });
    expect(container.querySelector('[data-board-shake="true"]')).not.toBeNull();

    unmount();
  });
});

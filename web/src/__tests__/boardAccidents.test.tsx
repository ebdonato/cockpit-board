import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { act, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { BoardApp } from '../board/BoardApp';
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

function makeRaceWithSpecialStates(): RaceView {
  return {
    phase: 'racing',
    subphase: '',
    round: 3,
    turnOrder: ['pilot-1', 'pilot-2'],
    activeIndex: 0,
    activePilotId: 'pilot-1',
    leaderLap: 1,
    restartCount: 0,
    restartWindowOpen: false,
    weather: {
      sunCount: 6,
      rainCount: 4,
      sunPct: 60,
      rainPct: 40,
      currentWeather: 'sun',
      activeWeatherPoint: 3,
      triggerLap: 1,
    },
    cars: [
      {
        pilotId: 'pilot-1',
        name: 'Ayrton',
        color: 'yellow',
        gridPosition: 1,
        position: 1,
        q: -8,
        r: 3,
        direction: 1,
        gear: 0,
        vl: 6,
        limiterGear: null,
        tireMismatch: false,
        status: 'oil_spin',
        tireType: 'slick',
        wear: { suspension: 0, tires: 0, spoiler: 0, brakes: 0 },
        reserveCar: true,
        lap: 1,
        started: true,
        progress: 0.4,
      },
      {
        pilotId: 'pilot-2',
        name: 'Alain',
        color: 'red',
        gridPosition: 2,
        position: 2,
        q: 5,
        r: -9,
        direction: 1,
        gear: 0,
        vl: 5,
        limiterGear: 6,
        tireMismatch: false,
        status: 'gravel',
        tireType: 'slick',
        wear: { suspension: 5, tires: 2, spoiler: 1, brakes: 0 },
        reserveCar: true,
        lap: 1,
        started: true,
        progress: 0.2,
        gravelExitHex: { q: 5, r: -9 },
        gravelDir: 1,
      },
      {
        pilotId: 'pilot-3',
        name: 'Nelson',
        color: 'blue',
        gridPosition: 3,
        position: 3,
        q: 3,
        r: -11,
        direction: 3,
        gear: 0,
        vl: 1,
        limiterGear: 2,
        tireMismatch: false,
        status: 'abandoned',
        tireType: 'slick',
        wear: { suspension: 10, tires: 2, spoiler: 3, brakes: 2 },
        reserveCar: false,
        lap: 0,
        started: true,
        progress: 0.1,
        abandonOrder: 1,
      },
    ],
    standings: [
      { position: 1, pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', gridPosition: 1, lap: 1, status: 'oil_spin' },
      { position: 2, pilotId: 'pilot-2', name: 'Alain', color: 'red', gridPosition: 2, lap: 1, status: 'gravel' },
      { position: 3, pilotId: 'pilot-3', name: 'Nelson', color: 'blue', gridPosition: 3, lap: 0, status: 'abandoned', abandonOrder: 1 },
    ],
  };
}

function makeRoom(race: RaceView, seq = 12): RoomSnapshot {
  return {
    protocolVersion: 1,
    seq,
    phase: race.phase,
    trackId: 'interlagos-f1',
    trackName: 'Interlagos (Grow F-1)',
    trackHash: 'c'.repeat(64),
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
      { id: 'pilot-3', name: 'Nelson', color: 'blue', connected: true, seatClaimed: true },
    ],
    race,
  };
}

describe('Tabuleiro — Estados Especiais (ÓLEO, BRITA, ABANDONO) e Banners de Incidentes (#18)', () => {
  beforeEach(() => {
    MockWS.instances = [];
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('renders oil_spin (ÓLEO), gravel (BRITA), removes abandoned car from SVG while dimming in dock, and displays floating banners for Nova Largada and incidents', async () => {
    const race = makeRaceWithSpecialStates();
    const fetchImpl = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.endsWith('/api/v1/info')) {
        return new Response(JSON.stringify(makeInfo()), { status: 200 });
      }
      if (url.endsWith('/api/v1/track')) {
        return new Response(JSON.stringify({ trackHash: 'c'.repeat(64), track: interlagosTrack }), { status: 200 });
      }
      return new Response(JSON.stringify(makeRoom(race)), { status: 200 });
    });

    const client = new CockpitClient({ fetchImpl: fetchImpl as unknown as typeof fetch });
    const { container } = render(
      <BoardApp
        client={client}
        wsUrl="ws://localhost:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[0];
    act(() => {
      ws.open();
      ws.receive({ type: 'snapshot', room: makeRoom(race) });
    });

    // Special states on SVG: oil_spin & gravel rendered with tags, abandoned car REMOVED from SVG!
    await waitFor(() => {
      expect(container.querySelector('[data-car-id="pilot-1"][data-car-status="oil_spin"]')).toBeInTheDocument();
      expect(container.querySelector('[data-car-id="pilot-2"][data-car-status="gravel"]')).toBeInTheDocument();
    });
    expect(container.querySelector('[data-car-id="pilot-3"]')).not.toBeInTheDocument();

    // Dock cards show DERRAP., BRITA, and dimmed ABAND.
    expect(screen.getByText('DERRAP.')).toBeInTheDocument();
    expect(screen.getAllByText('BRITA').length).toBeGreaterThanOrEqual(1);
    expect(screen.getByText('ABAND.')).toBeInTheDocument();
    expect(container.querySelector('[data-dock-card="pilot-3"]')).toHaveClass('opacity-45');

    // Floating incident banner for collision
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 13,
        room: makeRoom(race, 13),
        events: [
          {
            type: 'collision',
            pilotId: 'pilot-1',
            targetPilotId: 'pilot-2',
            highSpeed: true,
            triggeredRestart: false,
            wearDelta: { suspension: 2, tires: 1, spoiler: 1, brakes: 1 },
            targetWearDelta: { suspension: 1, spoiler: 2 },
          },
        ],
      });
    });
    const collBanner = await screen.findByRole('status');
    expect(collBanner).toHaveAttribute('data-banner-tone', 'danger');
    expect(collBanner.textContent).toMatch(/Colisão/i);
    expect(collBanner.textContent).toMatch(/Ayrton/i);

    // Floating red banner for Nova Largada + starting overlay shows Nova Largada #1!
    const restartRace: RaceView = {
      ...race,
      phase: 'starting',
      subphase: 'start_rolls',
      restartCount: 1,
      restartWindowOpen: true,
    };
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 14,
        room: makeRoom(restartRace, 14),
        events: [
          {
            type: 'restart_triggered',
            pilotId: 'pilot-1',
            restartCount: 1,
            causadorAbandoned: false,
            gridOrder: ['pilot-1', 'pilot-2'],
          },
        ],
      });
    });

    const restartBanner = await screen.findByRole('status');
    expect(restartBanner).toHaveAttribute('data-banner-tone', 'restart');
    expect(restartBanner.textContent).toMatch(/Nova Largada #1/i);
    expect(screen.getByText(/Nova Largada #1 · Semáforo/i)).toBeInTheDocument();
  });

  it('forwards gravelHex from RoomSnapshot to SVG positioning and virtual hex rendering', async () => {
    const base = makeRaceWithSpecialStates();
    const gravelHex = { q: 4, r: -12 };
    const race: RaceView = {
      ...base,
      cars: base.cars.map((c) =>
        c.pilotId === 'pilot-2'
          ? { ...c, q: 4, r: -11, gravelExitHex: { q: 4, r: -11 }, gravelHex, gravelDir: 4 }
          : c,
      ),
    };
    const fetchImpl = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.endsWith('/api/v1/info')) {
        return new Response(JSON.stringify(makeInfo()), { status: 200 });
      }
      if (url.endsWith('/api/v1/track')) {
        return new Response(JSON.stringify({ trackHash: 'c'.repeat(64), track: interlagosTrack }), { status: 200 });
      }
      return new Response(JSON.stringify(makeRoom(race)), { status: 200 });
    });

    const client = new CockpitClient({ fetchImpl: fetchImpl as unknown as typeof fetch });
    const { container } = render(
      <BoardApp
        client={client}
        wsUrl="ws://localhost:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    act(() => {
      MockWS.instances[0].open();
      MockWS.instances[0].receive({ type: 'snapshot', room: makeRoom(race) });
    });

    const expectedPx = hexToPixel(gravelHex.q, gravelHex.r, interlagosTrack.orientation, HEX_R);
    await waitFor(() => {
      expect(container.querySelector('[data-gravel-hex="4,-12"]')).not.toBeNull();
    });
    const carEl = container.querySelector('[data-car-id="pilot-2"]');
    const match = /translate\(([-\d.]+),([-\d.]+)\)/.exec(carEl?.getAttribute('transform') ?? '');
    expect(match).not.toBeNull();
    expect(Number(match![1])).toBeCloseTo(expectedPx.x, 1);
    expect(Number(match![2])).toBeCloseTo(expectedPx.y, 1);
  });
});

import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { act, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { BoardApp } from '../board/BoardApp';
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

function makeRace(weather: 'sun' | 'rain', activeWP: number): RaceView {
  return {
    phase: 'racing',
    subphase: '',
    round: 5,
    turnOrder: ['pilot-1', 'pilot-2'],
    activeIndex: 0,
    activePilotId: 'pilot-1',
    leaderLap: 2,
    restartCount: 0,
    restartWindowOpen: false,
    weather: {
      sunCount: 4,
      rainCount: 6,
      sunPct: 40,
      rainPct: 60,
      currentWeather: weather,
      activeWeatherPoint: activeWP,
      triggerLap: 2,
    },
    cars: [
      {
        pilotId: 'pilot-1',
        name: 'Ayrton',
        color: 'yellow',
        gridPosition: 1,
        position: 1,
        q: 3,
        r: -8,
        direction: 3,
        gear: 0,
        vl: weather === 'rain' ? 5 : 6,
        limiterGear: weather === 'rain' ? 6 : null,
        tireMismatch: weather === 'rain',
        status: 'pit_stopped',
        tireType: 'slick',
        wear: { suspension: 3, tires: 4, spoiler: 0, brakes: 0 },
        reserveCar: true,
        lap: 2,
        started: true,
        progress: 0.05,
      },
      {
        pilotId: 'pilot-2',
        name: 'Alain',
        color: 'red',
        gridPosition: 2,
        position: 2,
        q: 5,
        r: -8,
        direction: 3,
        gear: 2,
        vl: 6,
        limiterGear: null,
        tireMismatch: false,
        status: 'pit',
        tireType: 'rain',
        wear: { suspension: 0, tires: 1, spoiler: 0, brakes: 0 },
        reserveCar: true,
        lap: 1,
        started: true,
        progress: 0.96,
      },
    ],
    standings: [
      { position: 1, pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', gridPosition: 1, lap: 2, status: 'pit_stopped' },
      { position: 2, pilotId: 'pilot-2', name: 'Alain', color: 'red', gridPosition: 2, lap: 1, status: 'pit' },
    ],
  };
}

function makeRoom(race: RaceView, seq: number): RoomSnapshot {
  return {
    protocolVersion: 1,
    seq,
    phase: race.phase,
    trackId: 'interlagos-f1',
    trackName: 'Interlagos (Grow F-1)',
    trackHash: 'e'.repeat(64),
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

describe('Tabuleiro — Rotina Meteorológica, Camada de Chuva, BOX e Banners de Pit-Stop (#19)', () => {
  beforeEach(() => {
    MockWS.instances = [];
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('shows BOX marker on cars in Boxes, pulses active Ponto Meteorológico, toggles rain layer on weather_routine, and displays purple Pit-Stop banner', async () => {
    const sunRace = makeRace('sun', 6);
    const fetchImpl = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.endsWith('/api/v1/info')) {
        return new Response(JSON.stringify(makeInfo()), { status: 200 });
      }
      if (url.endsWith('/api/v1/track')) {
        return new Response(JSON.stringify({ trackHash: 'e'.repeat(64), track: interlagosTrack }), {
          status: 200,
        });
      }
      return new Response(JSON.stringify(makeRoom(sunRace, 20)), { status: 200 });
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
      ws.receive({ type: 'snapshot', room: makeRoom(sunRace, 20) });
    });

    // Cars in pit & pit_stopped show BOX marker on SVG, WP #6 pulses, NO rain layer during Sun!
    await waitFor(() => {
      expect(container.querySelector('[data-car-id="pilot-1"][data-car-status="pit"]')).toBeInTheDocument();
      expect(container.querySelector('[data-car-id="pilot-2"][data-car-status="pit"]')).toBeInTheDocument();
    });
    expect(container.querySelector('[data-wp-badge="6"][data-active="true"]')).toBeInTheDocument();
    expect(container.querySelector('[data-layer="rain-overlay"]')).not.toBeInTheDocument();

    // Trigger in-race Rotina Meteorológica -> Rain + WP #2!
    const rainRace = makeRace('rain', 2);
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 21,
        room: makeRoom(rainRace, 21),
        events: [
          {
            type: 'weather_routine',
            weather: 'rain',
            activeWeatherPoint: 2,
            triggerLap: 2,
            sunCount: 4,
            rainCount: 6,
            initial: false,
            triggeredByPilotId: 'pilot-1',
            triggeredWeatherPoint: 6,
          },
        ],
      });
    });

    await waitFor(() => {
      expect(container.querySelector('[data-layer="rain-overlay"]')).toBeInTheDocument();
    });
    expect(container.querySelector('[data-wp-badge="2"][data-active="true"]')).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveAttribute('data-banner-tone', 'weather');
    expect(screen.getByRole('status')).toHaveTextContent(/Rotina Meteorológica.*CHUVA.*Ponto #2/i);

    // Emit Pit-Stop action event -> floating purple pit banner!
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 22,
        room: makeRoom(rainRace, 22),
        events: [
          {
            type: 'pit_action',
            pilotId: 'pilot-1',
            pitAction: 'pit_repair',
            repairTrack: 'tires',
            repairKind: 'fast',
            wearBefore: 4,
            wearAfter: 0,
            tireType: 'rain',
          },
        ],
      });
    });

    await waitFor(() => {
      expect(screen.getByRole('status')).toHaveAttribute('data-banner-tone', 'pit');
    });
    expect(screen.getByRole('status')).toHaveTextContent(/Pit-Stop.*Ayrton.*Pneus.*Biscoito/i);
  });
});

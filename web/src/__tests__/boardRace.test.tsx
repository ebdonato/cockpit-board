import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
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

function makeInfo(isLoopback: boolean): ServerInfo {
  return {
    app: 'cockpit-digital',
    version: '0.1.0',
    protocolVersion: 1,
    lanUrls: ['http://192.168.1.25:8080'],
    playUrl: 'http://192.168.1.25:8080/play',
    activeIp: '192.168.1.25',
    port: 8080,
    offline: false,
    isLoopback,
    uiSlots: { board: 'official', controller: 'official' },
  };
}

function makeRace(overrides: Partial<RaceView> = {}): RaceView {
  return {
    phase: 'racing',
    subphase: '',
    round: 2,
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
      currentWeather: 'rain',
      activeWeatherPoint: 4,
      triggerLap: 2,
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
        tireType: 'rain',
        wear: { suspension: 0, tires: 2, spoiler: 0, brakes: 0 },
        reserveCar: true,
        lap: 2,
        started: true,
        progress: 0.4,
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
        vl: 5,
        limiterGear: 6,
        tireMismatch: true,
        status: 'racing',
        tireType: 'slick',
        wear: { suspension: 0, tires: 1, spoiler: 0, brakes: 0 },
        reserveCar: true,
        lap: 1,
        started: true,
        progress: 0.8,
      },
    ],
    standings: [
      { position: 1, pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', gridPosition: 1, lap: 2, status: 'racing' },
      { position: 2, pilotId: 'pilot-2', name: 'Alain', color: 'red', gridPosition: 2, lap: 1, status: 'racing' },
    ],
    ...overrides,
  };
}

function makeRoom(race: RaceView | null): RoomSnapshot {
  return {
    protocolVersion: 1,
    seq: 8,
    phase: race ? race.phase : 'lobby',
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

describe('Tabuleiro (Variante B — Mesa Grow Clássico) Live Race & Intent Preview', () => {
  beforeEach(() => {
    MockWS.instances = [];
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('shows localhost-only Iniciar Corrida button in Lobby and starts race on click', async () => {
    let started = false;
    const fetchImpl = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.endsWith('/api/v1/info')) {
        return new Response(JSON.stringify(makeInfo(true)), { status: 200 });
      }
      if (url.endsWith('/api/v1/track')) {
        return new Response(JSON.stringify({ trackHash: 'a'.repeat(64), track: interlagosTrack }), { status: 200 });
      }
      if (url.endsWith('/api/v1/host/start') && init?.method === 'POST') {
        started = true;
        return new Response(
          JSON.stringify(makeRoom(makeRace({ phase: 'starting', subphase: 'tire_selection' }))),
          { status: 200 },
        );
      }
      return new Response(JSON.stringify(makeRoom(null)), { status: 200 });
    });

    const client = new CockpitClient({ fetchImpl: fetchImpl as unknown as typeof fetch });
    render(
      <BoardApp
        client={client}
        wsUrl="ws://localhost:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    const startBtn = await screen.findByRole('button', { name: /Iniciar Corrida/i });
    fireEvent.click(startBtn);
    await waitFor(() => expect(started).toBe(true));
  });

  it('renders live race cars, active weather point, live intent trajectory preview, and podium overlay', async () => {
    const race = makeRace();
    const fetchImpl = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.endsWith('/api/v1/info')) {
        return new Response(JSON.stringify(makeInfo(false)), { status: 200 });
      }
      if (url.endsWith('/api/v1/track')) {
        return new Response(JSON.stringify({ trackHash: 'a'.repeat(64), track: interlagosTrack }), { status: 200 });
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

    // Weather window shows CHUVA and Ponto #4, cars rendered on SVG
    expect(await screen.findByText(/CHUVA/i)).toBeInTheDocument();
    expect(screen.getByText(/Ponto #4/i)).toBeInTheDocument();
    expect(container.querySelector('[data-car-id="pilot-1"]')).toBeInTheDocument();
    expect(container.querySelector('[data-car-id="pilot-2"]')).toBeInTheDocument();
    expect(container.querySelector('[data-layer="rain-overlay"]')).toBeInTheDocument();

    // Receive live WS intent frame -> illuminates trajectory preview on SVG and dock summary!
    act(() => {
      ws.receive({
        type: 'intent',
        pilotId: 'pilot-1',
        actionId: 'move-g3-b0-d3',
        preview: {
          type: 'move',
          gear: 3,
          useBrake: false,
          direction: 3,
          relativeAngleDeg: 0,
          steps: 3,
          from: { q: 5, r: -11 },
          path: [{ q: 4, r: -11 }, { q: 3, r: -11 }, { q: 2, r: -11 }],
          destination: { q: 2, r: -11 },
          outcome: 'track',
        },
      });
    });

    await waitFor(() => {
      expect(container.querySelector('[data-layer="intent-preview"]')).toBeInTheDocument();
    });
    expect(screen.getByText(/3ª 0° → Livre/i)).toBeInTheDocument();

    // Transition to finished -> Podium card appears!
    const finishedRace = makeRace({ phase: 'finished', finishReason: 'first_crosses' });
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 9,
        room: makeRoom(finishedRace),
        events: [{ type: 'race_finished', standings: finishedRace.standings, reason: 'first_crosses' }],
      });
    });

    expect(await screen.findByText(/Pódio Oficial/i)).toBeInTheDocument();
    expect(screen.getAllByText(/Bandeirada Final/i).length).toBeGreaterThanOrEqual(1);
    // Classification lists "Piloto · Equipe"
    expect(screen.getAllByText('Ayrton · Renoude').length).toBeGreaterThanOrEqual(1);
    expect(screen.getAllByText('Alain · Ferraro').length).toBeGreaterThanOrEqual(1);
  });

  it('shows the Cockpit signature in the Lobby and hides it during the race, the Pausa and the Pódio', async () => {
    const fetchImpl = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.endsWith('/api/v1/info')) {
        return new Response(JSON.stringify(makeInfo(false)), { status: 200 });
      }
      if (url.endsWith('/api/v1/track')) {
        return new Response(JSON.stringify({ trackHash: 'a'.repeat(64), track: interlagosTrack }), { status: 200 });
      }
      return new Response(JSON.stringify(makeRoom(null)), { status: 200 });
    });

    const client = new CockpitClient({ fetchImpl: fetchImpl as unknown as typeof fetch });
    render(
      <BoardApp
        client={client}
        wsUrl="ws://192.168.1.25:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    const logo = await screen.findByRole('img', { name: 'Cockpit' });
    // The hand-drawn kit art is embedded as-is (no font recreation of the letreiro).
    const kitSvg = readFileSync(
      resolve(repoRoot, 'docs', 'logo', 'kit', 'master', 'cockpit-horizontal-reversed.svg'),
      'utf8',
    );
    const embeddedSvg = readFileSync(
      resolve(repoRoot, 'web', 'src', 'board', 'assets', 'cockpit-horizontal-reversed.svg'),
      'utf8',
    );
    expect(embeddedSvg.trim()).toBe(kitSvg.trim());
    const art = logo.querySelector('svg');
    expect(art).not.toBeNull();
    expect(art!.getAttribute('viewBox')).toBe('0 0 996 256');
    expect(kitSvg).toContain(art!.querySelector('path')!.getAttribute('d')!);
    expect(art!.querySelector('circle')!.getAttribute('fill')).toBe('#EAB308');
    // Minimum width of the horizontal signature: 120 px.
    expect(Number(art!.getAttribute('width'))).toBeGreaterThanOrEqual(120);
    // Clear space: 1 x the ball diameter (50.5 of 996 units) on every side.
    const ballPx = (50.5 * Number(art!.getAttribute('width'))) / 996;
    for (const side of ['paddingTop', 'paddingRight', 'paddingBottom', 'paddingLeft'] as const) {
      expect(parseFloat(logo.style[side])).toBeGreaterThanOrEqual(ballPx);
    }

    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[0];
    act(() => {
      ws.open();
      ws.receive({ type: 'snapshot', room: makeRoom(makeRace()) });
    });
    expect(await screen.findByText(/CHUVA/i)).toBeInTheDocument();
    expect(screen.queryByRole('img', { name: 'Cockpit' })).toBeNull();

    act(() => {
      ws.receive({ type: 'snapshot', room: { ...makeRoom(makeRace({ phase: 'paused' })), seq: 9 } });
    });
    expect(await screen.findByText('Corrida Pausada')).toBeInTheDocument();
    expect(screen.queryByRole('img', { name: 'Cockpit' })).toBeNull();

    act(() => {
      ws.receive({ type: 'snapshot', room: { ...makeRoom(makeRace({ phase: 'finished' })), seq: 10 } });
    });
    expect(await screen.findByText('Pódio Oficial')).toBeInTheDocument();
    expect(screen.queryByRole('img', { name: 'Cockpit' })).toBeNull();
  });
});

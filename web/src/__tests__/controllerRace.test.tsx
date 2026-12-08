import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ControllerApp } from '../controller/ControllerApp';
import { CockpitClient, clearSavedSession, saveSession } from '../shared/client';
import type {
  AvailableAction,
  RaceView,
  RoomSnapshot,
  WsServerFrame,
} from '../shared/protocol';

class MockWS {
  static instances: MockWS[] = [];
  readyState = 0;
  sent: string[] = [];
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

  send(data: string) {
    this.sent.push(data);
  }

  close() {
    this.readyState = 3;
    this.onclose?.({ code: 1000 });
  }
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
    restartWindowOpen: true,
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
        q: 5,
        r: -11,
        direction: 3,
        gear: 2,
        vl: 5,
        limiterGear: 6,
        tireMismatch: false,
        status: 'racing',
        tireType: 'slick',
        wear: { suspension: 5, tires: 2, spoiler: 0, brakes: 1 },
        reserveCar: true,
        lap: 1,
        started: true,
        progress: 0.25,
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
        gear: 1,
        vl: 6,
        limiterGear: null,
        tireMismatch: false,
        status: 'racing',
        tireType: 'rain',
        wear: { suspension: 0, tires: 0, spoiler: 0, brakes: 0 },
        reserveCar: true,
        lap: 0,
        started: true,
        progress: 0.1,
      },
    ],
    standings: [
      { position: 1, pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', gridPosition: 1, lap: 1, status: 'racing' },
      { position: 2, pilotId: 'pilot-2', name: 'Alain', color: 'red', gridPosition: 2, lap: 0, status: 'racing' },
    ],
    ...overrides,
  };
}

function makeRoom(race: RaceView | null, seq = 5): RoomSnapshot {
  return {
    protocolVersion: 1,
    seq,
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

const sampleMoveActions: AvailableAction[] = [
  {
    actionId: 'move-g2-b0-d3',
    type: 'move',
    gear: 2,
    useBrake: false,
    direction: 3,
    relativeAngleDeg: 0,
    steps: 2,
    from: { q: 5, r: -11 },
    path: [{ q: 4, r: -11 }, { q: 3, r: -11 }],
    destination: { q: 3, r: -11 },
    outcome: 'track',
  },
  {
    actionId: 'move-g3-b0-d3',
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
  {
    actionId: 'move-g3-b0-d4',
    type: 'move',
    gear: 3,
    useBrake: false,
    direction: 4,
    relativeAngleDeg: 60,
    steps: 3,
    from: { q: 5, r: -11 },
    path: [],
    destination: { q: 5, r: -11 },
    outcome: 'gravel',
    gravelExitTo: { q: 5, r: -12 },
  },
];

describe('Painel de Controle (Variante C — Painel Grow Clássico)', () => {
  beforeEach(() => {
    MockWS.instances = [];
    clearSavedSession();
    saveSession({ pilotId: 'pilot-1', token: 'pilot-token-1234567890' });
  });

  afterEach(() => {
    clearSavedSession();
    vi.restoreAllMocks();
  });

  it('handles tire selection (% Sol / % Chuva) and 2d6 launch rolls with expectedSeq', async () => {
    const tireRace = makeRace({
      phase: 'starting',
      subphase: 'tire_selection',
      weather: {
        sunCount: 7,
        rainCount: 3,
        sunPct: 70,
        rainPct: 30,
        currentWeather: '',
        activeWeatherPoint: 0,
        triggerLap: 0,
      },
      cars: makeRace().cars.map((c) => ({ ...c, tireType: '', gear: 0, status: 'grid' })),
    });
    const launchRace = makeRace({
      phase: 'starting',
      subphase: 'start_rolls',
      weather: {
        sunCount: 7,
        rainCount: 3,
        sunPct: 70,
        rainPct: 30,
        currentWeather: 'rain',
        activeWeatherPoint: 2,
        triggerLap: 1,
      },
    });

    const submitted: Array<{ url: string; body: unknown }> = [];
    const fetchImpl = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.endsWith('/api/v1/room')) {
        return new Response(JSON.stringify(makeRoom(tireRace, 4)), { status: 200 });
      }
      if (url.endsWith('/api/v1/pilot/action')) {
        const parsed = JSON.parse(String(init?.body ?? '{}'));
        submitted.push({ url, body: parsed });
        return new Response(
          JSON.stringify({ seq: 5, room: makeRoom(launchRace, 5), events: [] }),
          { status: 200 },
        );
      }
      return new Response(null, { status: 204 });
    });

    const client = new CockpitClient({ fetchImpl: fetchImpl as unknown as typeof fetch });
    render(
      <ControllerApp
        client={client}
        wsUrl="ws://localhost:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[0];
    act(() => {
      ws.open();
      ws.receive({
        type: 'snapshot',
        room: makeRoom(tireRace, 4),
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: [
          { actionId: 'choose-tire-slick', type: 'choose_tire', tireType: 'slick' },
          { actionId: 'choose-tire-rain', type: 'choose_tire', tireType: 'rain' },
        ],
      });
    });

    // Shows public 10-card weather composition (70% Sol / 30% Chuva)
    expect(await screen.findByText(/70%/)).toBeInTheDocument();
    expect(screen.getByText(/30%/)).toBeInTheDocument();

    // Select Slick and confirm
    fireEvent.click(screen.getByRole('button', { name: /Slick/i }));
    await waitFor(() => expect(submitted.length).toBe(1));
    expect(submitted[0].body).toEqual({
      expectedSeq: 4,
      action: { type: 'choose_tire', tireType: 'slick' },
    });

    // Receive start_rolls phase update
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 5,
        room: makeRoom(launchRace, 5),
        events: [],
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: [{ actionId: 'roll-launch', type: 'roll_launch' }],
      });
    });

    const rollBtn = await screen.findByRole('button', { name: /Largar \(rolar 2d6\)/i });
    fireEvent.click(rollBtn);
    await waitFor(() => expect(submitted.length).toBe(2));
    expect(submitted[1].body).toEqual({
      expectedSeq: 5,
      action: { type: 'roll_launch' },
    });
  });

  it('renders 4 wear tracks, SVG Gear Arc with Pino Limitador, emits live intent, and confirms via keyboard slider', async () => {
    const race = makeRace();
    const intentsSent: Array<string | null> = [];
    const actionsSent: unknown[] = [];

    const fetchImpl = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.endsWith('/api/v1/room')) {
        return new Response(JSON.stringify(makeRoom(race, 10)), { status: 200 });
      }
      if (url.endsWith('/api/v1/pilot/intent')) {
        const parsed = JSON.parse(String(init?.body ?? '{}')) as { actionId: string | null };
        intentsSent.push(parsed.actionId);
        return new Response(null, { status: 204 });
      }
      if (url.endsWith('/api/v1/pilot/action')) {
        const parsed = JSON.parse(String(init?.body ?? '{}'));
        actionsSent.push(parsed);
        return new Response(
          JSON.stringify({ seq: 11, room: makeRoom(race, 11), events: [] }),
          { status: 200 },
        );
      }
      return new Response(null, { status: 204 });
    });

    const client = new CockpitClient({ fetchImpl: fetchImpl as unknown as typeof fetch });
    const { container } = render(
      <ControllerApp
        client={client}
        wsUrl="ws://localhost:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    act(() => {
      MockWS.instances[0].open();
      MockWS.instances[0].receive({
        type: 'snapshot',
        room: makeRoom(race, 10),
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: sampleMoveActions,
      });
    });

    // 4 classic Grow wear tracks always visible at top
    expect(await screen.findByText('SUSPENSÃO')).toBeInTheDocument();
    expect(screen.getByText('PNEUS')).toBeInTheDocument();
    expect(screen.getByText('SPOILER')).toBeInTheDocument();
    expect(screen.getByText('FREIOS')).toBeInTheDocument();

    // SVG Gear Arc with Pino Limitador at VL+1 (VL=5 -> Limiter on 6ª)
    expect(container.querySelector('[data-gear-arc="true"]')).toBeInTheDocument();
    expect(container.querySelector('[data-limiter-pin="6"]')).toBeInTheDocument();

    // Select gear 3 on arc, then pick 0° direction -> emits live PUT /api/v1/pilot/intent!
    const gear3Node = container.querySelector('[data-gear-node="3"]') as Element;
    expect(gear3Node).toBeTruthy();
    fireEvent.click(gear3Node);

    const straightBtn = screen.getByRole('button', { name: /^0°/i });
    fireEvent.click(straightBtn);

    await waitFor(() => expect(intentsSent).toContain('move-g3-b0-d3'));

    // Slider shows DESLIZE PARA CONFIRMAR >>> and supports keyboard confirmation!
    const slider = screen.getByRole('slider', { name: /Deslize para confirmar/i });
    expect(screen.getByText(/DESLIZE PARA CONFIRMAR/i)).toBeInTheDocument();
    fireEvent.keyDown(slider, { key: 'Enter' });

    await waitFor(() => expect(actionsSent.length).toBe(1));
    expect(actionsSent[0]).toEqual({
      expectedSeq: 10,
      action: {
        type: 'move',
        actionId: 'move-g3-b0-d3',
        gear: 3,
        direction: 3,
        useBrake: false,
      },
    });
  });

  it('shows waiting turn screen while keeping the 4 wear tracks visible at the top', async () => {
    const waitingRace = makeRace({ activeIndex: 1, activePilotId: 'pilot-2' });
    const client = new CockpitClient({
      fetchImpl: vi.fn(async () => new Response(JSON.stringify(makeRoom(waitingRace, 12)), { status: 200 })) as unknown as typeof fetch,
    });

    render(
      <ControllerApp
        client={client}
        wsUrl="ws://localhost:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    act(() => {
      MockWS.instances[0].open();
      MockWS.instances[0].receive({
        type: 'snapshot',
        room: makeRoom(waitingRace, 12),
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: [],
      });
    });

    expect(await screen.findByText(/Vez de Alain/i)).toBeInTheDocument();
    expect(screen.getByText('SUSPENSÃO')).toBeInTheDocument();
    expect(screen.getByText('PNEUS')).toBeInTheDocument();
  });

  it('prevents accidental short tap on SlideToConfirm and confirms only when dragged past 78%', async () => {
    const race = makeRace();
    const actionsSent: unknown[] = [];

    const fetchImpl = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.endsWith('/api/v1/room')) {
        return new Response(JSON.stringify(makeRoom(race, 10)), { status: 200 });
      }
      if (url.endsWith('/api/v1/pilot/action')) {
        actionsSent.push(JSON.parse(String(init?.body ?? '{}')));
        return new Response(JSON.stringify({ seq: 11, room: makeRoom(race, 11), events: [] }), { status: 200 });
      }
      return new Response(null, { status: 204 });
    });

    const client = new CockpitClient({ fetchImpl: fetchImpl as unknown as typeof fetch });
    const { container } = render(
      <ControllerApp
        client={client}
        wsUrl="ws://localhost:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    act(() => {
      MockWS.instances[0].open();
      MockWS.instances[0].receive({
        type: 'snapshot',
        room: makeRoom(race, 10),
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: sampleMoveActions,
      });
    });

    fireEvent.click(container.querySelector('[data-gear-node="3"]') as Element);
    fireEvent.click(screen.getByRole('button', { name: /\+60°/i })); // gravel danger action

    const slider = screen.getByRole('slider', { name: /Deslize para confirmar/i });
    vi.spyOn(slider, 'getBoundingClientRect').mockReturnValue({
      left: 0,
      top: 0,
      right: 248,
      bottom: 48,
      width: 248,
      height: 48,
      x: 0,
      y: 0,
      toJSON: () => ({}),
    });

    // Short drag (30% of 200px travel = 60px) -> must NOT confirm
    fireEvent.pointerDown(slider, { pointerId: 1, clientX: 10 });
    fireEvent.pointerMove(slider, { pointerId: 1, clientX: 70 });
    fireEvent.pointerUp(slider, { pointerId: 1, clientX: 70 });
    expect(actionsSent.length).toBe(0);

    // Full drag (90% of 200px travel = 180px) -> confirms!
    fireEvent.pointerDown(slider, { pointerId: 2, clientX: 10 });
    fireEvent.pointerMove(slider, { pointerId: 2, clientX: 190 });
    fireEvent.pointerUp(slider, { pointerId: 2, clientX: 190 });

    await waitFor(() => expect(actionsSent.length).toBe(1));
  });
});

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

function makeRace(overrides: Partial<RaceView> = {}): RaceView {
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
        q: 5,
        r: -11,
        direction: 3,
        gear: 5,
        vl: 6,
        limiterGear: null,
        tireMismatch: false,
        status: 'racing',
        tireType: 'slick',
        wear: { suspension: 0, tires: 1, spoiler: 0, brakes: 1 },
        reserveCar: true,
        lap: 1,
        started: true,
        progress: 0.3,
      },
      {
        pilotId: 'pilot-2',
        name: 'Alain',
        color: 'red',
        gridPosition: 2,
        position: 2,
        q: 0,
        r: -11,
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
        progress: 0.2,
      },
    ],
    standings: [
      { position: 1, pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', gridPosition: 1, lap: 1, status: 'racing' },
      { position: 2, pilotId: 'pilot-2', name: 'Alain', color: 'red', gridPosition: 2, lap: 1, status: 'racing' },
    ],
    ...overrides,
  };
}

function makeRoom(race: RaceView, seq = 15): RoomSnapshot {
  return {
    protocolVersion: 1,
    seq,
    phase: race.phase,
    trackId: 'interlagos-f1',
    trackName: 'Interlagos (Grow F-1)',
    trackHash: 'b'.repeat(64),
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

describe('Painel de Controle — Freios, Alerta de Risco, Derrapagem e Brita (#18)', () => {
  beforeEach(() => {
    MockWS.instances = [];
    clearSavedSession();
    saveSession({ pilotId: 'pilot-1', token: 'pilot-token-ticket18-0001' });
  });

  afterEach(() => {
    clearSavedSession();
    vi.restoreAllMocks();
  });

  it('toggles tactile brake pedal (-1 casa), shows wear delta, alerts danger slider on collision/abandonment, and submits useBrake: true', async () => {
    const race = makeRace();
    const intentsSent: Array<string | null> = [];
    const actionsSent: unknown[] = [];

    const actions: AvailableAction[] = [
      {
        actionId: 'move-g5-b0-d3',
        type: 'move',
        gear: 5,
        useBrake: false,
        direction: 3,
        relativeAngleDeg: 0,
        steps: 5,
        from: { q: 5, r: -11 },
        path: [{ q: 4, r: -11 }, { q: 3, r: -11 }, { q: 2, r: -11 }, { q: 1, r: -11 }],
        destination: { q: 1, r: -11 },
        outcome: 'collision',
        collisionTargetPilotId: 'pilot-2',
        wearDelta: { suspension: 2, tires: 1, spoiler: 1, brakes: 1 },
      },
      {
        actionId: 'move-g5-b1-d3',
        type: 'move',
        gear: 5,
        useBrake: true,
        direction: 3,
        relativeAngleDeg: 0,
        steps: 4,
        from: { q: 5, r: -11 },
        path: [{ q: 4, r: -11 }, { q: 3, r: -11 }, { q: 2, r: -11 }, { q: 1, r: -11 }],
        destination: { q: 1, r: -11 },
        outcome: 'track',
        wearDelta: { tires: 1, brakes: 1 },
      },
    ];

    const fetchImpl = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.endsWith('/api/v1/room')) {
        return new Response(JSON.stringify(makeRoom(race, 15)), { status: 200 });
      }
      if (url.endsWith('/api/v1/pilot/intent')) {
        const body = JSON.parse(String(init?.body ?? '{}')) as { actionId: string | null };
        intentsSent.push(body.actionId);
        return new Response(null, { status: 204 });
      }
      if (url.endsWith('/api/v1/pilot/action')) {
        actionsSent.push(JSON.parse(String(init?.body ?? '{}')));
        return new Response(JSON.stringify({ seq: 16, room: makeRoom(race, 16), events: [] }), { status: 200 });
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
    act(() => {
      MockWS.instances[0].open();
      MockWS.instances[0].receive({
        type: 'snapshot',
        room: makeRoom(race, 15),
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: actions,
      });
    });

    // Without brake: 0° direction is collision -> slider enters red danger alert mode!
    const dirBtnCollision = await screen.findByRole('button', { name: /0°.*Batida/i });
    fireEvent.click(dirBtnCollision);
    const slider = screen.getByRole('slider', { name: /Deslize para confirmar/i });
    expect(slider).toHaveAttribute('data-danger', 'true');

    // Toggle brake pedal ON -> now 0° is Livre (-1 casa) with +1 Pneus · +1 Freios!
    const brakeBtn = screen.getByRole('button', { name: /Freio/i });
    expect(brakeBtn).not.toBeDisabled();
    fireEvent.click(brakeBtn);
    expect(brakeBtn).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByText('-1 casa')).toBeInTheDocument();

    const dirBtnClear = screen.getByRole('button', { name: /0°.*Livre/i });
    fireEvent.click(dirBtnClear);

    await waitFor(() => expect(intentsSent).toContain('move-g5-b1-d3'));
    expect(screen.getByText(/\+1 Pneus · \+1 Freios/i)).toBeInTheDocument();
    expect(slider).toHaveAttribute('data-danger', 'false');

    fireEvent.keyDown(slider, { key: 'Enter' });
    await waitFor(() => expect(actionsSent.length).toBe(1));
    expect(actionsSent[0]).toEqual({
      expectedSeq: 15,
      action: {
        type: 'move',
        actionId: 'move-g5-b1-d3',
        gear: 5,
        direction: 3,
        useBrake: true,
      },
    });
  });

  it('renders dedicated Derrapagem (oil_straighten) 6-direction flow and submits chosen direction', async () => {
    const race = makeRace();
    race.cars[0].status = 'oil_spin';
    race.cars[0].gear = 0;

    const actionsSent: unknown[] = [];
    const oilActions: AvailableAction[] = [0, 1, 2, 3, 4, 5].map((d) => ({
      actionId: `oil-straighten-d${d}`,
      type: 'oil_straighten',
      gear: 0,
      direction: d,
      steps: 0,
      from: { q: -8, r: 3 },
      destination: { q: -8, r: 3 },
      outcome: 'oil',
    }));

    const fetchImpl = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.endsWith('/api/v1/room')) {
        return new Response(JSON.stringify(makeRoom(race, 20)), { status: 200 });
      }
      if (url.endsWith('/api/v1/pilot/action')) {
        actionsSent.push(JSON.parse(String(init?.body ?? '{}')));
        return new Response(JSON.stringify({ seq: 21, room: makeRoom(race, 21), events: [] }), { status: 200 });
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
    act(() => {
      MockWS.instances[0].open();
      MockWS.instances[0].receive({
        type: 'snapshot',
        room: makeRoom(race, 20),
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: oilActions,
      });
    });

    expect(await screen.findByText(/Derrapagem/i)).toBeInTheDocument();
    expect(screen.getByText('SUSPENSÃO')).toBeInTheDocument(); // 4 wear tracks stay visible

    const dir4Btn = screen.getByRole('button', { name: /D4/i });
    fireEvent.click(dir4Btn);

    const slider = screen.getByRole('slider', { name: /Deslize para confirmar/i });
    fireEvent.keyDown(slider, { key: 'Enter' });

    await waitFor(() => expect(actionsSent.length).toBe(1));
    expect(actionsSent[0]).toEqual({
      expectedSeq: 20,
      action: {
        type: 'oil_straighten',
        actionId: 'oil-straighten-d4',
        direction: 4,
      },
    });
  });

  it('renders dedicated Brita (gravel_return) and blocked stay_stopped flows', async () => {
    const race = makeRace();
    race.cars[0].status = 'gravel';
    race.cars[0].gear = 0;
    race.cars[0].gravelExitHex = { q: 5, r: -9 };
    race.cars[0].gravelDir = 1;

    const actionsSent: unknown[] = [];
    const gravelActions: AvailableAction[] = [
      {
        actionId: 'gravel-return-self',
        type: 'gravel_return',
        gear: 1,
        direction: 3,
        steps: 1,
        from: { q: 5, r: -9 },
        path: [{ q: 5, r: -9 }],
        destination: { q: 5, r: -9 },
        outcome: 'track',
      },
      {
        actionId: 'gravel-return-d3',
        type: 'gravel_return',
        gear: 1,
        direction: 3,
        steps: 1,
        from: { q: 5, r: -9 },
        path: [{ q: 4, r: -9 }],
        destination: { q: 4, r: -9 },
        outcome: 'track',
      },
    ];

    const fetchImpl = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.endsWith('/api/v1/room')) {
        return new Response(JSON.stringify(makeRoom(race, 30)), { status: 200 });
      }
      if (url.endsWith('/api/v1/pilot/action')) {
        actionsSent.push(JSON.parse(String(init?.body ?? '{}')));
        return new Response(JSON.stringify({ seq: 31, room: makeRoom(race, 31), events: [] }), { status: 200 });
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
        room: makeRoom(race, 30),
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: gravelActions,
      });
    });

    expect(await screen.findByText(/Retorno da Brita/i)).toBeInTheDocument();
    const selfHexBtn = screen.getByRole('button', { name: /Casa de saída/i });
    fireEvent.click(selfHexBtn);

    const slider = screen.getByRole('slider', { name: /Deslize para confirmar/i });
    fireEvent.keyDown(slider, { key: 'Enter' });

    await waitFor(() => expect(actionsSent.length).toBe(1));
    expect(actionsSent[0]).toEqual({
      expectedSeq: 30,
      action: {
        type: 'gravel_return',
        actionId: 'gravel-return-self',
        destination: { q: 5, r: -9 },
      },
    });

    // Now test A-16 completely blocked (stay_stopped)!
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 31,
        room: makeRoom(race, 31),
        events: [],
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: [
          {
            actionId: 'stay-stopped',
            type: 'stay_stopped',
            gear: 0,
            steps: 0,
            from: { q: 5, r: -9 },
            destination: { q: 5, r: -9 },
            outcome: 'track',
          },
        ],
      });
    });

    const stayBtn = await screen.findByRole('button', { name: /Permanecer parado/i });
    fireEvent.click(stayBtn);
    fireEvent.keyDown(screen.getByRole('slider', { name: /Deslize para confirmar/i }), { key: 'Enter' });

    await waitFor(() => expect(actionsSent.length).toBe(2));
    expect(actionsSent[1]).toEqual({
      expectedSeq: 31,
      action: {
        type: 'stay_stopped',
        actionId: 'stay-stopped',
      },
    });
  });

  it('labels adjacent gravel_return buttons with step direction (dirBetween) even when auto-orientation shares the same direction', async () => {
    const race = makeRace();
    race.cars[0].status = 'gravel';
    race.cars[0].gear = 0;
    race.cars[0].q = 5;
    race.cars[0].r = -9;
    race.cars[0].gravelExitHex = { q: 5, r: -9 };
    race.cars[0].gravelHex = { q: 5, r: -10 };
    race.cars[0].gravelDir = 4;

    const gravelActions: AvailableAction[] = [
      {
        actionId: 'gravel-return-self',
        type: 'gravel_return',
        gear: 1,
        direction: 3,
        steps: 1,
        from: { q: 5, r: -9 },
        path: [{ q: 5, r: -9 }],
        destination: { q: 5, r: -9 },
        outcome: 'track',
      },
      {
        actionId: 'gravel-return-d3',
        type: 'gravel_return',
        gear: 1,
        direction: 3,
        steps: 1,
        from: { q: 5, r: -9 },
        path: [{ q: 4, r: -9 }],
        destination: { q: 4, r: -9 },
        outcome: 'track',
      },
      {
        actionId: 'gravel-return-d5',
        type: 'gravel_return',
        gear: 1,
        direction: 3, // same auto-oriented heading!
        steps: 1,
        from: { q: 5, r: -9 },
        path: [{ q: 6, r: -10 }],
        destination: { q: 6, r: -10 },
        outcome: 'track',
      },
    ];

    const fetchImpl = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.endsWith('/api/v1/room')) {
        return new Response(JSON.stringify(makeRoom(race, 40)), { status: 200 });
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
    act(() => {
      MockWS.instances[0].open();
      MockWS.instances[0].receive({
        type: 'snapshot',
        room: makeRoom(race, 40),
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: gravelActions,
      });
    });

    expect(await screen.findByRole('button', { name: /Casa de saída/i })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Adjacente D3/i })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Adjacente D5/i })).toBeInTheDocument();
  });
});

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
    round: 2,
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
        gear: 2,
        vl: 5,
        limiterGear: 6,
        tireMismatch: false,
        status: 'racing',
        tireType: 'slick',
        wear: { suspension: 1, tires: 1, spoiler: 0, brakes: 1 },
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
        progress: 0.15,
      },
    ],
    standings: [
      {
        position: 1,
        pilotId: 'pilot-1',
        name: 'Ayrton',
        color: 'yellow',
        gridPosition: 1,
        lap: 1,
        status: 'racing',
      },
      {
        position: 2,
        pilotId: 'pilot-2',
        name: 'Alain',
        color: 'red',
        gridPosition: 2,
        lap: 1,
        status: 'racing',
      },
    ],
    ...overrides,
  };
}

function makeRoom(race: RaceView, seq = 10): RoomSnapshot {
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

function makeMoveAction(
  overrides: Partial<AvailableAction> & {
    actionId: string;
    gear: number;
    direction: number;
    relativeAngleDeg: number;
  },
): AvailableAction {
  return {
    type: 'move',
    useBrake: false,
    steps: overrides.gear,
    from: { q: 5, r: -11 },
    path: [],
    destination: { q: 5 - overrides.gear, r: -11 },
    outcome: 'track',
    ...overrides,
  };
}

async function mountController(
  race: RaceView,
  availableActions: AvailableAction[],
  seq = 10,
) {
  const intentsSent: Array<string | null> = [];
  const actionsSent: unknown[] = [];

  const fetchImpl = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    if (url.endsWith('/api/v1/room')) {
      return new Response(JSON.stringify(makeRoom(race, seq)), { status: 200 });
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
        JSON.stringify({ seq: seq + 1, room: makeRoom(race, seq + 1), events: [] }),
        { status: 200 },
      );
    }
    return new Response(null, { status: 204 });
  });

  const client = new CockpitClient({ fetchImpl: fetchImpl as unknown as typeof fetch });
  const renderResult = render(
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
      room: makeRoom(race, seq),
      self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
      availableActions,
    });
  });

  await waitFor(() => expect(screen.getByText(/SUA VEZ DE PILOTAR|Vez de|Largada|Corrida Pausada/i)).toBeInTheDocument());

  return { ...renderResult, ws, intentsSent, actionsSent };
}

describe('Painel de Controle — Preservação de seleções e layout mobile (#58)', () => {
  beforeEach(() => {
    MockWS.instances = [];
    clearSavedSession();
    saveSession({ pilotId: 'pilot-1', token: 'pilot-token-1234567890' });
  });

  afterEach(() => {
    clearSavedSession();
    vi.restoreAllMocks();
  });

  it('preserves selected direction when switching gears, updates Prévia de Jogada, and submits the new action', async () => {
    const actions: AvailableAction[] = [
      makeMoveAction({ actionId: 'move-g2-b0-d3', gear: 2, direction: 3, relativeAngleDeg: 0 }),
      makeMoveAction({ actionId: 'move-g2-b0-d4', gear: 2, direction: 4, relativeAngleDeg: 60 }),
      makeMoveAction({ actionId: 'move-g3-b0-d3', gear: 3, direction: 3, relativeAngleDeg: 0 }),
      makeMoveAction({ actionId: 'move-g3-b0-d4', gear: 3, direction: 4, relativeAngleDeg: 60 }),
    ];

    const { container, intentsSent, actionsSent } = await mountController(makeRace(), actions);

    // Select 0° in gear 2 (current gear)
    fireEvent.click(screen.getByRole('button', { name: /^0°/i }));
    await waitFor(() => expect(intentsSent).toEqual(['move-g2-b0-d3']));

    // Switch to gear 3 -> 0° must stay selected and Prévia de Jogada updates immediately
    fireEvent.click(container.querySelector('[data-gear-node="3"]') as Element);

    expect(screen.getByRole('button', { name: /^0°/i })).toHaveAttribute('aria-pressed', 'true');
    await waitFor(() => expect(intentsSent).toEqual(['move-g2-b0-d3', 'move-g3-b0-d3']));

    // Confirming submits the preserved gear 3 + 0° action
    fireEvent.keyDown(screen.getByRole('slider', { name: /Deslize para confirmar/i }), {
      key: 'Enter',
    });

    await waitFor(() => expect(actionsSent).toHaveLength(1));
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

  it('clears direction and Prévia de Jogada without auto-fallback when direction is illegal in the new gear', async () => {
    const actions: AvailableAction[] = [
      makeMoveAction({ actionId: 'move-g2-b0-d3', gear: 2, direction: 3, relativeAngleDeg: 0 }),
      makeMoveAction({ actionId: 'move-g3-b0-d3', gear: 3, direction: 3, relativeAngleDeg: 0 }),
      makeMoveAction({ actionId: 'move-g3-b0-d4', gear: 3, direction: 4, relativeAngleDeg: 60 }),
    ];

    const { container, intentsSent } = await mountController(makeRace(), actions);

    // Switch to gear 3 and select +60°
    fireEvent.click(container.querySelector('[data-gear-node="3"]') as Element);
    fireEvent.click(screen.getByRole('button', { name: /\+60°/i }));
    await waitFor(() => expect(intentsSent).toContain('move-g3-b0-d4'));

    // Switch back to gear 2 where +60° does not exist (only 0° exists)
    fireEvent.click(container.querySelector('[data-gear-node="2"]') as Element);

    // 0° must NOT be auto-selected and intent must be cleared
    expect(screen.getByRole('button', { name: /^0°/i })).toHaveAttribute('aria-pressed', 'false');
    await waitFor(() => expect(intentsSent[intentsSent.length - 1]).toBeNull());
  });

  it('preserves Freio and direction when switching to another gear that supports braking, and disables Freio while keeping direction when switching to a gear without brake support', async () => {
    const actions: AvailableAction[] = [
      // Gear 1: no brake support
      makeMoveAction({ actionId: 'move-g1-b0-d3', gear: 1, useBrake: false, direction: 3, relativeAngleDeg: 0 }),
      // Gear 2: supports brake
      makeMoveAction({ actionId: 'move-g2-b0-d3', gear: 2, useBrake: false, direction: 3, relativeAngleDeg: 0 }),
      makeMoveAction({ actionId: 'move-g2-b1-d3', gear: 2, useBrake: true, direction: 3, relativeAngleDeg: 0, steps: 1 }),
      // Gear 3: supports brake
      makeMoveAction({ actionId: 'move-g3-b0-d3', gear: 3, useBrake: false, direction: 3, relativeAngleDeg: 0 }),
      makeMoveAction({ actionId: 'move-g3-b1-d3', gear: 3, useBrake: true, direction: 3, relativeAngleDeg: 0, steps: 2 }),
    ];

    const { container, intentsSent, actionsSent } = await mountController(makeRace(), actions);

    // On gear 2: turn on Freio and select 0°
    const brakeBtn = screen.getByRole('button', { name: /Freio/i });
    fireEvent.click(brakeBtn);
    expect(brakeBtn).toHaveAttribute('aria-pressed', 'true');
    fireEvent.click(screen.getByRole('button', { name: /^0°/i }));
    await waitFor(() => expect(intentsSent[intentsSent.length - 1]).toBe('move-g2-b1-d3'));

    // Switch to gear 3 (supports brake) -> Freio and 0° stay selected
    fireEvent.click(container.querySelector('[data-gear-node="3"]') as Element);
    expect(screen.getByRole('button', { name: /Freio/i })).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByRole('button', { name: /^0°/i })).toHaveAttribute('aria-pressed', 'true');
    await waitFor(() => expect(intentsSent[intentsSent.length - 1]).toBe('move-g3-b1-d3'));

    // Switch to gear 1 (does NOT support brake) -> Freio disables, 0° stays selected without brake
    fireEvent.click(container.querySelector('[data-gear-node="1"]') as Element);
    expect(screen.getByRole('button', { name: /Freio/i })).toHaveAttribute('aria-pressed', 'false');
    expect(screen.getByRole('button', { name: /Freio/i })).toBeDisabled();
    expect(screen.getByRole('button', { name: /^0°/i })).toHaveAttribute('aria-pressed', 'true');
    await waitFor(() => expect(intentsSent[intentsSent.length - 1]).toBe('move-g1-b0-d3'));

    // Switch back to gear 3, re-enable Freio, confirm sends useBrake: true
    fireEvent.click(container.querySelector('[data-gear-node="3"]') as Element);
    fireEvent.click(screen.getByRole('button', { name: /Freio/i }));
    fireEvent.click(screen.getByRole('button', { name: /^0°/i }));
    fireEvent.click(container.querySelector('[data-gear-node="2"]') as Element);
    fireEvent.keyDown(screen.getByRole('slider', { name: /Deslize para confirmar/i }), {
      key: 'Enter',
    });

    await waitFor(() => expect(actionsSent).toHaveLength(1));
    expect(actionsSent[0]).toEqual({
      expectedSeq: 10,
      action: {
        type: 'move',
        actionId: 'move-g2-b1-d3',
        gear: 2,
        direction: 3,
        useBrake: true,
      },
    });
  });

  it('preserves selected direction when toggling Freio on and off, updates Prévia de Jogada, and submits updated payload', async () => {
    const actions: AvailableAction[] = [
      makeMoveAction({ actionId: 'move-g2-b0-d3', gear: 2, useBrake: false, direction: 3, relativeAngleDeg: 0, steps: 2 }),
      makeMoveAction({ actionId: 'move-g2-b1-d3', gear: 2, useBrake: true, direction: 3, relativeAngleDeg: 0, steps: 1 }),
    ];

    const { intentsSent, actionsSent } = await mountController(makeRace(), actions);

    // Select 0° without brake
    fireEvent.click(screen.getByRole('button', { name: /^0°/i }));
    await waitFor(() => expect(intentsSent).toEqual(['move-g2-b0-d3']));

    // Toggle Freio ON -> 0° remains selected and intent switches to move-g2-b1-d3
    const brakeBtn = screen.getByRole('button', { name: /Freio/i });
    fireEvent.click(brakeBtn);
    expect(brakeBtn).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByRole('button', { name: /^0°/i })).toHaveAttribute('aria-pressed', 'true');
    await waitFor(() => expect(intentsSent).toEqual(['move-g2-b0-d3', 'move-g2-b1-d3']));

    // Toggle Freio OFF -> 0° remains selected and intent switches back to move-g2-b0-d3
    fireEvent.click(brakeBtn);
    expect(brakeBtn).toHaveAttribute('aria-pressed', 'false');
    expect(screen.getByRole('button', { name: /^0°/i })).toHaveAttribute('aria-pressed', 'true');
    await waitFor(() =>
      expect(intentsSent).toEqual(['move-g2-b0-d3', 'move-g2-b1-d3', 'move-g2-b0-d3']),
    );

    // Toggle Freio ON again and confirm -> submits useBrake: true
    fireEvent.click(brakeBtn);
    fireEvent.keyDown(screen.getByRole('slider', { name: /Deslize para confirmar/i }), {
      key: 'Enter',
    });

    await waitFor(() => expect(actionsSent).toHaveLength(1));
    expect(actionsSent[0]).toEqual({
      expectedSeq: 10,
      action: {
        type: 'move',
        actionId: 'move-g2-b1-d3',
        gear: 2,
        direction: 3,
        useBrake: true,
      },
    });
  });

  it('clears direction and Prévia de Jogada when toggling Freio makes the selected direction illegal', async () => {
    const actions: AvailableAction[] = [
      makeMoveAction({ actionId: 'move-g2-b0-d3', gear: 2, useBrake: false, direction: 3, relativeAngleDeg: 0 }),
      makeMoveAction({ actionId: 'move-g2-b0-d4', gear: 2, useBrake: false, direction: 4, relativeAngleDeg: 60 }),
      // With brake, only 0° is legal (+60° is not available)
      makeMoveAction({ actionId: 'move-g2-b1-d3', gear: 2, useBrake: true, direction: 3, relativeAngleDeg: 0, steps: 1 }),
    ];

    const { intentsSent } = await mountController(makeRace(), actions);

    // Select +60° without brake
    fireEvent.click(screen.getByRole('button', { name: /\+60°/i }));
    await waitFor(() => expect(intentsSent).toEqual(['move-g2-b0-d4']));

    // Toggle Freio ON -> +60° is illegal with brake, so direction is cleared and intent becomes null
    fireEvent.click(screen.getByRole('button', { name: /Freio/i }));
    expect(screen.getByRole('button', { name: /Freio/i })).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByRole('button', { name: /^0°/i })).toHaveAttribute('aria-pressed', 'false');
    await waitFor(() => expect(intentsSent).toEqual(['move-g2-b0-d4', null]));
  });

  it('clears previous turn selections when a new turn starts or when the turn passes to another pilot', async () => {
    const actions: AvailableAction[] = [
      makeMoveAction({ actionId: 'move-g2-b0-d3', gear: 2, useBrake: false, direction: 3, relativeAngleDeg: 0 }),
      makeMoveAction({ actionId: 'move-g2-b1-d3', gear: 2, useBrake: true, direction: 3, relativeAngleDeg: 0, steps: 1 }),
    ];

    const { ws } = await mountController(makeRace(), actions, 10);

    // Select Freio + 0° during seq 10
    fireEvent.click(screen.getByRole('button', { name: /Freio/i }));
    fireEvent.click(screen.getByRole('button', { name: /^0°/i }));
    expect(screen.getByRole('button', { name: /Freio/i })).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByRole('button', { name: /^0°/i })).toHaveAttribute('aria-pressed', 'true');

    // Turn passes to pilot-2 (seq 11)
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 11,
        room: makeRoom(makeRace({ activeIndex: 1, activePilotId: 'pilot-2' }), 11),
        events: [],
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: [],
      });
    });
    expect(await screen.findByText(/Vez de Alain/i)).toBeInTheDocument();

    // New turn for pilot-1 arrives (seq 12) -> old Freio and direction must be cleared
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 12,
        room: makeRoom(makeRace({ activeIndex: 0, activePilotId: 'pilot-1' }), 12),
        events: [],
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: actions,
      });
    });

    await waitFor(() => expect(screen.getByText(/SUA VEZ DE PILOTAR/i)).toBeInTheDocument());
    expect(screen.getByRole('button', { name: /Freio/i })).toHaveAttribute('aria-pressed', 'false');
    expect(screen.getByRole('button', { name: /^0°/i })).toHaveAttribute('aria-pressed', 'false');
  });

  it('uses dynamic viewport height (min-h-dvh) and compact flow without forced vertical stretching across active turn, Pit-Stop, recovery, launch, and waiting screens', async () => {
    const moveActions: AvailableAction[] = [
      makeMoveAction({ actionId: 'move-g2-b0-d3', gear: 2, direction: 3, relativeAngleDeg: 0 }),
    ];

    // 1. Active normal turn
    const { container, ws } = await mountController(makeRace(), moveActions, 10);

    const rootEl = container.firstElementChild as HTMLElement;
    expect(rootEl).toHaveClass('min-h-dvh');
    expect(rootEl).not.toHaveClass('min-h-screen');

    const activeMain = container.querySelector('main') as HTMLElement;
    expect(activeMain).toBeInTheDocument();
    expect(activeMain).not.toHaveClass('flex-1');

    const racingWrapper = activeMain.parentElement as HTMLElement;
    expect(racingWrapper).not.toHaveClass('justify-between');
    expect(racingWrapper).not.toHaveClass('flex-1');
    expect(racingWrapper).not.toHaveClass('overflow-y-auto');

    // SlideToConfirm footer sits right after main in the same compact container
    const confirmFooter = container.querySelector('footer') as HTMLElement;
    expect(confirmFooter).toBeInTheDocument();
    expect(confirmFooter.parentElement).toBe(racingWrapper);

    // 2. Pit-Stop screen
    const pitRace = makeRace({
      cars: makeRace().cars.map((c) =>
        c.pilotId === 'pilot-1' ? { ...c, status: 'pit_stopped', gear: 0 } : c,
      ),
    });
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 11,
        room: makeRoom(pitRace, 11),
        events: [],
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: [
          {
            actionId: 'pit-repair-tires-slick',
            type: 'pit_repair',
            repairTrack: 'tires',
            tireType: 'slick',
          },
        ],
      });
    });
    await waitFor(() => expect(screen.getByText(/Pit-Stop/i)).toBeInTheDocument());
    expect(rootEl).toHaveClass('min-h-dvh');
    expect(container.querySelector('main')).not.toHaveClass('flex-1');
    expect(container.querySelector('main')?.parentElement).not.toHaveClass('justify-between');

    // 3. Recovery screen (Derrapagem)
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 12,
        room: makeRoom(makeRace(), 12),
        events: [],
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: [
          { actionId: 'oil-dir-3', type: 'oil_straighten', direction: 3 },
        ],
      });
    });
    await waitFor(() => expect(screen.getByText(/Derrapagem/i)).toBeInTheDocument());
    expect(rootEl).toHaveClass('min-h-dvh');
    expect(container.querySelector('main')).not.toHaveClass('flex-1');
    expect(container.querySelector('main')?.parentElement).not.toHaveClass('justify-between');

    // 4. Waiting screen (!isMyTurn)
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 13,
        room: makeRoom(makeRace({ activeIndex: 1, activePilotId: 'pilot-2' }), 13),
        events: [],
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: [],
      });
    });
    await waitFor(() => expect(screen.getByText(/Vez de Alain/i)).toBeInTheDocument());
    expect(rootEl).toHaveClass('min-h-dvh');
    expect(container.querySelector('main')).not.toHaveClass('flex-1');
    expect(container.querySelector('main')).not.toHaveClass('justify-center');

    // 5. Starting (Largada) screen
    const startingRace = makeRace({
      phase: 'starting',
      subphase: 'tire_selection',
      cars: makeRace().cars.map((c) => ({ ...c, tireType: '', gear: 0, status: 'grid' })),
    });
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 14,
        room: makeRoom(startingRace, 14),
        events: [],
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: [
          { actionId: 'choose-tire-slick', type: 'choose_tire', tireType: 'slick' },
          { actionId: 'choose-tire-rain', type: 'choose_tire', tireType: 'rain' },
        ],
      });
    });
    await waitFor(() => expect(screen.getByText(/Largada Oficial/i)).toBeInTheDocument());
    expect(rootEl).toHaveClass('min-h-dvh');
    expect(container.querySelector('main')).not.toHaveClass('flex-1');
    expect(container.querySelector('main')).not.toHaveClass('overflow-y-auto');

    // 6. Finished screen
    const finishedRace = makeRace({ phase: 'finished' });
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 15,
        room: makeRoom(finishedRace, 15),
        events: [],
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: [],
      });
    });
    await waitFor(() => expect(screen.getByText(/Corrida Encerrada/i)).toBeInTheDocument());
    expect(rootEl).toHaveClass('min-h-dvh');
    expect(container.querySelector('main')).not.toHaveClass('flex-1');

    // 7. Lobby screen
    const lobbyRoom: RoomSnapshot = {
      ...makeRoom(makeRace(), 16),
      phase: 'lobby',
      race: null,
    };
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 16,
        room: lobbyRoom,
        events: [],
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: [],
      });
    });
    await waitFor(() => expect(screen.getByText(/Seu carro no Lobby/i)).toBeInTheDocument());
    expect(rootEl).toHaveClass('min-h-dvh');
    expect(container.querySelector('main')).not.toHaveClass('flex-1');
    expect(container.querySelector('footer')).not.toHaveClass('mt-auto');
  });
});

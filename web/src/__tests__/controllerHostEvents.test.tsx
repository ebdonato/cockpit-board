import { act, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ControllerApp } from '../controller/ControllerApp';
import { CockpitClient, loadSavedSession, saveSession } from '../shared/client';
import type { RaceView, RoomSnapshot, WsServerFrame } from '../shared/protocol';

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

  send(data: string) {
    this.sent.push(data);
  }

  receive(frame: WsServerFrame) {
    this.onmessage?.({ data: JSON.stringify(frame) });
  }

  close() {
    this.readyState = 3;
    this.onclose?.({ code: 1000 });
  }
}

function makeRace(phase: RaceView['phase'] = 'racing'): RaceView {
  return {
    phase,
    subphase: '',
    round: 2,
    turnOrder: ['pilot-1', 'pilot-2'],
    activeIndex: 0,
    activePilotId: phase === 'paused' || phase === 'finished' ? '' : 'pilot-1',
    leaderLap: 2,
    restartCount: 0,
    restartWindowOpen: false,
    weather: {
      sunCount: 6,
      rainCount: 4,
      sunPct: 60,
      rainPct: 40,
      currentWeather: 'sun',
      activeWeatherPoint: 3,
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
        tireType: 'slick',
        wear: { suspension: 1, tires: 2, spoiler: 0, brakes: 0 },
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
        vl: 6,
        limiterGear: null,
        tireMismatch: false,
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
  };
}

function makeRoom(race: RaceView | null, seq = 10): RoomSnapshot {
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

describe('Painel de Controle: Pausa, Desfazer, Transferência e Pós-Corrida', () => {
  beforeEach(() => {
    localStorage.clear();
    MockWS.instances = [];
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('shows Corrida Pausada overlay while keeping wear tracks visible and shows Undo transparency banner', async () => {
    saveSession({ pilotId: 'pilot-1', token: 'tok-p1-valid-123456' });
    const pausedRoom = makeRoom(makeRace('paused'), 11);

    const fetchImpl = vi.fn(async () => new Response(JSON.stringify(pausedRoom), { status: 200 }));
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
        room: pausedRoom,
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: [],
      });
    });

    expect(await screen.findByText(/Corrida Pausada/i)).toBeInTheDocument();
    expect(screen.getByText(/SUSPENSÃO/i)).toBeInTheDocument();
    expect(screen.queryByText(/DESLIZE PARA CONFIRMAR/i)).not.toBeInTheDocument();

    // Receive undo_applied state_update -> transparent banner appears!
    const racingRoom = makeRoom(makeRace('racing'), 12);
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 12,
        room: racingRoom,
        events: [
          {
            type: 'undo_applied',
            revertedSeq: 10,
            undoDepth: 1,
            revertedEventsCount: 1,
            reason: 'Movimento de Ayrton',
          },
        ],
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: [],
      });
    });

    expect(await screen.findByText(/Desfazer/i)).toBeInTheDocument();
    expect(screen.getByText(/Movimento de Ayrton/i)).toBeInTheDocument();
  });

  it('claims one-time transfer token from /play?transfer=... and stores rotated token', async () => {
    const racingRoom = makeRoom(makeRace('racing'), 14);
    let claimedToken = '';

    const fetchImpl = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.endsWith('/api/v1/session/transfer') && init?.method === 'POST') {
        const body = JSON.parse(String(init.body)) as { transferToken: string };
        claimedToken = body.transferToken;
        return new Response(
          JSON.stringify({
            pilotId: 'pilot-1',
            token: 'new-rotated-token-999999',
            pilot: { id: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true, seatClaimed: true },
          }),
          { status: 200 },
        );
      }
      return new Response(JSON.stringify(racingRoom), { status: 200 });
    });

    const client = new CockpitClient({ fetchImpl: fetchImpl as unknown as typeof fetch });
    render(
      <ControllerApp
        client={client}
        initialTransferToken="transfer-secret-token-123456"
        wsUrl="ws://localhost:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    await waitFor(() => expect(claimedToken).toBe('transfer-secret-token-123456'));
    await waitFor(() =>
      expect(loadSavedSession()).toEqual({
        pilotId: 'pilot-1',
        token: 'new-rotated-token-999999',
      }),
    );
    expect(await screen.findByText(/Ayrton/i)).toBeInTheDocument();
  });

  it('clears session and shows PT-BR notice on SESSION_TRANSFERRED and transitions cleanly on new_race_ready / room_reset', async () => {
    saveSession({ pilotId: 'pilot-1', token: 'old-token-1234567890' });
    const finishedRoom = makeRoom(makeRace('finished'), 20);

    const fetchImpl = vi.fn(async () => new Response(JSON.stringify(finishedRoom), { status: 200 }));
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
        room: finishedRoom,
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: [],
      });
    });

    expect(await screen.findByText(/Corrida Encerrada/i)).toBeInTheDocument();

    // Host triggers Nova Corrida (mesmo grupo) -> pilot returns to Lobby preserving identity!
    const lobbyRoom = makeRoom(null, 21);
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 21,
        room: lobbyRoom,
        events: [{ type: 'new_race_ready' }],
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: [],
      });
    });

    expect(await screen.findByText(/Seu carro no Lobby/i)).toBeInTheDocument();
    expect(loadSavedSession()?.token).toBe('old-token-1234567890');

    // Now Host transfers or resets -> SESSION_TRANSFERRED clears session and shows PT-BR notice!
    act(() => {
      ws.receive({
        type: 'error',
        error: {
          code: 'SESSION_TRANSFERRED',
          message: 'Seu carro foi transferido para outro aparelho pelo Anfitrião.',
        },
      });
    });

    expect(
      await screen.findByText(/Seu carro foi transferido para outro aparelho pelo Anfitrião/i),
    ).toBeInTheDocument();
    expect(loadSavedSession()).toBeNull();
  });
});

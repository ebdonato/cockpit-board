import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ControllerApp } from '../controller/ControllerApp';
import { CockpitClient, clearSavedSession, saveSession } from '../shared/client';
import type {
  AvailableAction,
  CarView,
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

function makePitRace(carOverrides: Partial<CarView> = {}): RaceView {
  const car1: CarView = {
    pilotId: 'pilot-1',
    name: 'Ayrton',
    color: 'yellow',
    gridPosition: 1,
    position: 1,
    q: 0,
    r: -8,
    direction: 3,
    gear: 0,
    vl: 3,
    limiterGear: 4,
    tireMismatch: true,
    status: 'pit_stopped',
    tireType: 'slick',
    wear: { suspension: 8, tires: 4, spoiler: 4, brakes: 2 },
    reserveCar: true,
    lap: 2,
    started: true,
    progress: 0.08,
    ...carOverrides,
  };
  return {
    phase: 'racing',
    subphase: '',
    round: 9,
    turnOrder: ['pilot-1'],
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
      triggerLap: 3,
    },
    cars: [car1],
    standings: [
      {
        position: 1,
        pilotId: 'pilot-1',
        name: 'Ayrton',
        color: 'yellow',
        gridPosition: 1,
        lap: 2,
        status: car1.status,
      },
    ],
  };
}

function makeRoom(race: RaceView, seq = 30): RoomSnapshot {
  return {
    protocolVersion: 1,
    seq,
    phase: race.phase,
    trackId: 'interlagos-f1',
    trackName: 'Interlagos (Grow F-1)',
    trackHash: 'd'.repeat(64),
    settings: {
      totalLaps: 7,
      weatherDeck: { sun: 6, rain: 6 },
      maxTurnAngleDeg: 60,
      turnOrder: 'fixed',
      finishRule: 'all_finish',
    },
    pilots: [{ id: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true, seatClaimed: true }],
    race,
  };
}

describe('Painel de Controle — Modo Pit-Stop completo e Boxes (#19)', () => {
  beforeEach(() => {
    MockWS.instances = [];
    clearSavedSession();
    saveSession({ pilotId: 'pilot-1', token: 'pilot-token-ticket19-0001' });
  });

  afterEach(() => {
    clearSavedSession();
    vi.restoreAllMocks();
  });

  it('keeps all 4 wear tracks visible at top, displays Fast/Slow/Não Reparável indicators, selects target tire compound, and submits pit_repair', async () => {
    const race = makePitRace();
    const actionsSent: unknown[] = [];
    const intentsSent: Array<string | null> = [];

    const pitActions: AvailableAction[] = [
      {
        actionId: 'pit-repair-tires-slick',
        type: 'pit_repair',
        repairTrack: 'tires',
        repairKind: 'fast',
        repairTargetValue: 0,
        tireType: 'slick',
        from: { q: 0, r: -8 },
        destination: { q: 0, r: -8 },
        outcome: 'boxes',
      },
      {
        actionId: 'pit-repair-tires-rain',
        type: 'pit_repair',
        repairTrack: 'tires',
        repairKind: 'fast',
        repairTargetValue: 0,
        tireType: 'rain',
        from: { q: 0, r: -8 },
        destination: { q: 0, r: -8 },
        outcome: 'boxes',
      },
      {
        actionId: 'pit-repair-spoiler',
        type: 'pit_repair',
        repairTrack: 'spoiler',
        repairKind: 'slow',
        repairTargetValue: 3,
        from: { q: 0, r: -8 },
        destination: { q: 0, r: -8 },
        outcome: 'boxes',
      },
      {
        actionId: 'pit-repair-brakes',
        type: 'pit_repair',
        repairTrack: 'brakes',
        repairKind: 'fast',
        repairTargetValue: 0,
        from: { q: 0, r: -8 },
        destination: { q: 0, r: -8 },
        outcome: 'boxes',
      },
      {
        actionId: 'pit-change-tire-rain',
        type: 'pit_change_tire',
        tireType: 'rain',
        from: { q: 0, r: -8 },
        destination: { q: 0, r: -8 },
        outcome: 'boxes',
      },
      {
        actionId: 'pit-release-d4',
        type: 'pit_request_release',
        gear: 1,
        steps: 1,
        direction: 4,
        relativeAngleDeg: 60,
        from: { q: 0, r: -8 },
        path: [{ q: 0, r: -9 }],
        destination: { q: 0, r: -9 },
        outcome: 'track',
      },
    ];

    const fetchImpl = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.endsWith('/api/v1/room')) {
        return new Response(JSON.stringify(makeRoom(race, 30)), { status: 200 });
      }
      if (url.endsWith('/api/v1/pilot/intent')) {
        const body = JSON.parse(String(init?.body ?? '{}')) as { actionId: string | null };
        intentsSent.push(body.actionId);
        return new Response(null, { status: 204 });
      }
      if (url.endsWith('/api/v1/pilot/action')) {
        actionsSent.push(JSON.parse(String(init?.body ?? '{}')));
        return new Response(JSON.stringify({ seq: 31, room: makeRoom(race, 31), events: [] }), {
          status: 200,
        });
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
        room: makeRoom(race, 30),
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: pitActions,
      });
    });

    // 4 wear tracks stay visible at the top!
    expect(await screen.findByLabelText(/Trilhas de desgaste/i)).toBeInTheDocument();

    // Pit-Stop section shows Fast / Slow / Não Reparável clearly
    expect(screen.getByRole('region', { name: /Pit-Stop/i })).toBeInTheDocument();
    expect(screen.getByText('Não Reparável')).toBeInTheDocument();
    expect(screen.getByText(/Reparo Lento/i)).toBeInTheDocument();
    expect(screen.getAllByText(/Reparo Rápido/i).length).toBeGreaterThanOrEqual(2);

    // Suspension 8-9 button must be disabled!
    const suspBtn = screen.getByRole('button', { name: /Suspensão.*Não Reparável/i });
    expect(suspBtn).toBeDisabled();

    // Choose target tire compound = Biscoito, then select Pneus fast repair -> publishes intent pit-repair-tires-rain!
    const rainCompoundBtn = screen.getByRole('button', { name: /🌧️ Biscoito/i });
    fireEvent.click(rainCompoundBtn);

    const repairTiresBtn = screen.getByRole('button', { name: /Reparar Pneus/i });
    fireEvent.click(repairTiresBtn);

    await waitFor(() => expect(intentsSent).toContain('pit-repair-tires-rain'));

    // Confirm via SlideToConfirm (keyboard Enter)
    const slider = screen.getByRole('slider', { name: /Deslize para confirmar/i });
    fireEvent.keyDown(slider, { key: 'Enter' });

    await waitFor(() => expect(actionsSent.length).toBe(1));
    expect(actionsSent[0]).toEqual({
      expectedSeq: 30,
      action: {
        type: 'pit_repair',
        actionId: 'pit-repair-tires-rain',
        repairTrack: 'tires',
        tireType: 'rain',
      },
    });
  });

  it('supports isolated tire change when Tires == 0 (A-10) and mechanic signal 2d6 button with doubles feedback', async () => {
    const race = makePitRace({
      wear: { suspension: 0, tires: 0, spoiler: 0, brakes: 0 },
      tireType: 'slick',
    });
    const actionsSent: unknown[] = [];

    const pitActions: AvailableAction[] = [
      {
        actionId: 'pit-change-tire-rain',
        type: 'pit_change_tire',
        tireType: 'rain',
        from: { q: 0, r: -8 },
        destination: { q: 0, r: -8 },
        outcome: 'boxes',
      },
      {
        actionId: 'pit-release-d4',
        type: 'pit_request_release',
        gear: 1,
        steps: 1,
        direction: 4,
        relativeAngleDeg: 60,
        from: { q: 0, r: -8 },
        path: [{ q: 0, r: -9 }],
        destination: { q: 0, r: -9 },
        outcome: 'track',
      },
    ];

    const fetchImpl = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.endsWith('/api/v1/room')) {
        return new Response(JSON.stringify(makeRoom(race, 40)), { status: 200 });
      }
      if (url.endsWith('/api/v1/pilot/action')) {
        actionsSent.push(JSON.parse(String(init?.body ?? '{}')));
        return new Response(
          JSON.stringify({
            seq: 41,
            room: makeRoom(race, 41),
            events: [
              {
                type: 'pit_action',
                pilotId: 'pilot-1',
                pitAction: 'pit_request_release',
                dice: [5, 5],
                released: false,
                reason: 'doubles',
                to: { q: 0, r: -8 },
              },
            ],
          }),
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
    act(() => {
      MockWS.instances[0].open();
      MockWS.instances[0].receive({
        type: 'snapshot',
        room: makeRoom(race, 40),
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
        availableActions: pitActions,
      });
    });

    // Isolated tire swap option is visible even with 0 wear (A-10)
    expect(
      await screen.findByRole('button', { name: /Trocar pneu para Biscoito/i }),
    ).toBeInTheDocument();

    // Click "Pedir Sinal do Mecânico (rolar 2d6)" directly!
    const releaseBtn = screen.getByRole('button', {
      name: /Pedir Sinal do Mecânico \(rolar 2d6\)/i,
    });
    fireEvent.click(releaseBtn);

    await waitFor(() => expect(actionsSent.length).toBe(1));
    expect(actionsSent[0]).toEqual({
      expectedSeq: 40,
      action: {
        type: 'pit_request_release',
        actionId: 'pit-release-d4',
        direction: 4,
      },
    });

    // Simulate WS state_update confirming doubles -> feedback displayed in UI!
    act(() => {
      MockWS.instances[0].receive({
        type: 'state_update',
        seq: 41,
        room: makeRoom(race, 41),
        availableActions: pitActions,
        events: [
          {
            type: 'pit_action',
            pilotId: 'pilot-1',
            pitAction: 'pit_request_release',
            dice: [5, 5],
            released: false,
            reason: 'doubles',
            to: { q: 0, r: -8 },
          },
        ],
      });
    });

    expect(await screen.findByText(/5\+5.*Dobradinha/i)).toBeInTheDocument();
  });
});

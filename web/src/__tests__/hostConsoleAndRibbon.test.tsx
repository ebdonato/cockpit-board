import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { BoardApp } from '../board/BoardApp';
import { HostApp } from '../host/HostApp';
import { CockpitClient } from '../shared/client';
import type {
  EventsResponse,
  HostExtras,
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
      { id: 'pilot-2', name: 'Alain', color: 'red', connected: false, seatClaimed: true },
    ],
    race,
  };
}

const sampleEvents: EventsResponse = {
  currentSeq: 10,
  oldestSeq: 1,
  truncated: false,
  transitions: [
    { seq: 9, events: [{ type: 'race_paused' }] },
    { seq: 10, events: [{ type: 'race_resumed', phase: 'racing' }] },
  ],
};

describe('Tabuleiro (LAN vs localhost) e Tela Dedicada do Anfitrião (/host)', () => {
  beforeEach(() => {
    MockWS.instances = [];
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('omits Anfitrião ribbon and all administrative controls from DOM on LAN Board', async () => {
    const pausedRoom = makeRoom(makeRace('paused'), 11);
    const fetchImpl = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.endsWith('/api/v1/info')) return new Response(JSON.stringify(makeInfo(false)), { status: 200 });
      if (url.endsWith('/api/v1/track')) {
        return new Response(JSON.stringify({ trackHash: 'a'.repeat(64), track: interlagosTrack }), { status: 200 });
      }
      return new Response(JSON.stringify(pausedRoom), { status: 200 });
    });

    const client = new CockpitClient({ fetchImpl: fetchImpl as unknown as typeof fetch });
    render(
      <BoardApp
        client={client}
        wsUrl="ws://192.168.1.25:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    expect(await screen.findByText(/Corrida Pausada/i)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Anfitrião/i })).not.toBeInTheDocument();
    expect(screen.queryByLabelText(/Controles do Anfitrião/i)).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Retomar Corrida/i })).not.toBeInTheDocument();

    // Even in finished phase on LAN, no post-race host buttons exist
    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    act(() => {
      MockWS.instances[0].open();
      MockWS.instances[0].receive({
        type: 'state_update',
        seq: 12,
        room: makeRoom(makeRace('finished'), 12),
        events: [{ type: 'race_finished', standings: makeRace('finished').standings, reason: 'host_early_finish' }],
      });
    });

    expect(await screen.findByText(/Pódio Oficial/i)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Nova Corrida/i })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Resetar Sala/i })).not.toBeInTheDocument();
  });

  it('provides collapsible localhost Anfitrião ribbon with Pause, Undo, Transfer QR modal, and Post-Race controls', async () => {
    const called: string[] = [];
    const racingRoom = makeRoom(makeRace('racing'), 10);
    const hostExtras: HostExtras = { canUndo: true, undoDepth: 2 };

    const fetchImpl = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? 'GET';
      called.push(`${method} ${url}`);
      if (url.endsWith('/api/v1/info')) return new Response(JSON.stringify(makeInfo(true)), { status: 200 });
      if (url.endsWith('/api/v1/track')) {
        return new Response(JSON.stringify({ trackHash: 'a'.repeat(64), track: interlagosTrack }), { status: 200 });
      }
      if (url.endsWith('/api/v1/host/status')) {
        return new Response(JSON.stringify(hostExtras), { status: 200 });
      }
      if (url.endsWith('/api/v1/host/tracks')) {
        return new Response(JSON.stringify({ activeTrackId: 'interlagos-f1', tracks: [], invalidTracks: [] }), { status: 200 });
      }
      if (url.endsWith('/api/v1/host/pause') && method === 'POST') {
        return new Response(JSON.stringify(makeRoom(makeRace('paused'), 11)), { status: 200 });
      }
      if (url.endsWith('/api/v1/host/undo') && method === 'POST') {
        return new Response(
          JSON.stringify({
            seq: 12,
            room: racingRoom,
            events: [{ type: 'undo_applied', revertedSeq: 9, undoDepth: 1, revertedEventsCount: 1, reason: 'Movimento de Ayrton' }],
          }),
          { status: 200 },
        );
      }
      if (url.endsWith('/api/v1/host/pilots/pilot-1/transfer') && method === 'POST') {
        return new Response(
          JSON.stringify({
            pilotId: 'pilot-1',
            pilotName: 'Ayrton',
            pilotColor: 'yellow',
            transferToken: '0123456789abcdef0123456789abcdef',
            url: 'http://192.168.1.25:8080/play?transfer=0123456789abcdef0123456789abcdef',
          }),
          { status: 200 },
        );
      }
      if (url.endsWith('/api/v1/host/new-race') && method === 'POST') {
        return new Response(JSON.stringify({ seq: 15, room: makeRoom(null, 15), events: [{ type: 'new_race_ready' }] }), { status: 200 });
      }
      return new Response(JSON.stringify(racingRoom), { status: 200 });
    });

    const client = new CockpitClient({ fetchImpl: fetchImpl as unknown as typeof fetch });
    render(
      <BoardApp
        client={client}
        wsUrl="ws://localhost:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    const toggleBtn = await screen.findByRole('button', { name: /Anfitrião/i });
    fireEvent.click(toggleBtn);

    const ribbon = await screen.findByLabelText(/Controles do Anfitrião/i);
    expect(within(ribbon).getByRole('button', { name: /Desfazer.*\(2\)/i })).toBeEnabled();

    // Pause race
    fireEvent.click(within(ribbon).getByRole('button', { name: /Pausar Corrida/i }));
    await waitFor(() => expect(called).toContain('POST /api/v1/host/pause'));
    expect(await screen.findByRole('heading', { name: /Corrida Pausada/i })).toBeInTheDocument();

    // Undo action
    fireEvent.click(within(ribbon).getByRole('button', { name: /Desfazer/i }));
    await waitFor(() => expect(called).toContain('POST /api/v1/host/undo'));

    // Generate one-time Transfer QR modal for Ayrton
    const transferButtons = within(ribbon).getAllByRole('button', { name: /Transferir/i });
    fireEvent.click(transferButtons[0]);
    await waitFor(() => expect(called).toContain('POST /api/v1/host/pilots/pilot-1/transfer'));
    expect(await screen.findByText(/Transferir aparelho/i)).toBeInTheDocument();
    expect(within(screen.getByRole('dialog')).getByText('Ayrton · Renoude')).toBeInTheDocument();
    expect(
      screen.getByText(/play\?transfer=0123456789abcdef0123456789abcdef/i),
    ).toBeInTheDocument();

    // Close modal & switch to finished -> Post-Race Nova Corrida (mesmo grupo) works!
    fireEvent.click(screen.getByRole('button', { name: /Fechar/i }));
    const ws = MockWS.instances[MockWS.instances.length - 1];
    act(() => {
      ws.open();
      ws.receive({
        type: 'state_update',
        seq: 14,
        room: makeRoom(makeRace('finished'), 14),
        events: [{ type: 'race_finished', standings: makeRace('finished').standings, reason: 'all_finish' }],
        host: { canUndo: false, undoDepth: 0 },
      });
    });

    const newRaceBtns = await screen.findAllByRole('button', { name: /Nova Corrida \(mesmo grupo\)/i });
    fireEvent.click(newRaceBtns[0]);
    await waitFor(() => expect(called).toContain('POST /api/v1/host/new-race'));
  });

  it('shows the four new Equipes in the Anfitrião console pilot list', async () => {
    const room: RoomSnapshot = {
      ...makeRoom(null),
      pilots: [
        { id: 'pilot-1', name: 'Jim', color: 'black', connected: true, seatClaimed: true },
        { id: 'pilot-2', name: 'Graham', color: 'purple', connected: true, seatClaimed: true },
        { id: 'pilot-3', name: 'Jackie', color: 'pink', connected: true, seatClaimed: true },
        { id: 'pilot-4', name: 'Jochen', color: 'brown', connected: false, seatClaimed: true },
      ],
    };
    const localFetch = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.endsWith('/api/v1/info')) return new Response(JSON.stringify(makeInfo(true)), { status: 200 });
      if (url.includes('/api/v1/events')) return new Response(JSON.stringify(sampleEvents), { status: 200 });
      return new Response(JSON.stringify(room), { status: 200 });
    });

    render(
      <HostApp
        client={new CockpitClient({ fetchImpl: localFetch as unknown as typeof fetch })}
        wsUrl="ws://localhost:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    expect(await screen.findByText('Jim · Lutus')).toBeInTheDocument();
    expect(screen.getByText('Graham · Purple Cow')).toBeInTheDocument();
    expect(screen.getByText('Jackie · Maria Chave')).toBeInTheDocument();
    expect(screen.getByText('Jochen · Alpino')).toBeInTheDocument();
  });

  it('guards /host console cleanly on LAN and renders full console on localhost', async () => {
    // 1. LAN access -> friendly PT-BR loopback guard, NO controls
    const lanFetch = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.endsWith('/api/v1/info')) return new Response(JSON.stringify(makeInfo(false)), { status: 200 });
      return new Response(JSON.stringify(makeRoom(makeRace('racing'))), { status: 200 });
    });
    const { unmount } = render(
      <HostApp
        client={new CockpitClient({ fetchImpl: lanFetch as unknown as typeof fetch })}
        wsUrl="ws://192.168.1.25:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    expect(await screen.findByText(/Acesso restrito ao computador local/i)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Pausar Corrida/i })).not.toBeInTheDocument();
    unmount();

    // 2. Localhost access -> full management console with pilots, pause, undo, transfer, abandon, and event history
    const hostCalls: string[] = [];
    const localFetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? 'GET';
      hostCalls.push(`${method} ${url}`);
      if (url.endsWith('/api/v1/info')) return new Response(JSON.stringify(makeInfo(true)), { status: 200 });
      if (url.endsWith('/api/v1/host/status')) {
        return new Response(JSON.stringify({ canUndo: false, undoDepth: 0, undoBlockedByLaunch: true }), { status: 200 });
      }
      if (url.endsWith('/api/v1/host/tracks')) {
        return new Response(JSON.stringify({ activeTrackId: 'interlagos-f1', tracks: [], invalidTracks: [] }), { status: 200 });
      }
      if (url.includes('/api/v1/events')) {
        return new Response(JSON.stringify(sampleEvents), { status: 200 });
      }
      if (url.endsWith('/api/v1/host/pilots/pilot-2/abandon') && method === 'POST') {
        return new Response(
          JSON.stringify({
            seq: 11,
            room: makeRoom(makeRace('racing'), 11),
            events: [{ type: 'pilot_abandoned', pilotId: 'pilot-2', reason: 'manual' }],
          }),
          { status: 200 },
        );
      }
      return new Response(JSON.stringify(makeRoom(makeRace('racing'), 10)), { status: 200 });
    });

    render(
      <HostApp
        client={new CockpitClient({ fetchImpl: localFetch as unknown as typeof fetch })}
        wsUrl="ws://localhost:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    expect(await screen.findByRole('heading', { name: /Painel do Anfitrião/i })).toBeInTheDocument();
    expect(await screen.findByText(/Histórico Recente/i)).toBeInTheDocument();
    expect(screen.getByText(/rolagens 2d6/i)).toBeInTheDocument();
    expect(screen.getByText('Ayrton · Renoude')).toBeInTheDocument();
    expect(screen.getByText('Alain · Ferraro')).toBeInTheDocument();

    // Trigger manual Abandono for Alain (requires confirmation click)
    const abandonBtns = screen.getAllByRole('button', { name: /Abandono/i });
    fireEvent.click(abandonBtns[1]);
    const confirmAbandon = await screen.findByRole('button', { name: /Confirmar Abandono/i });
    fireEvent.click(confirmAbandon);
    await waitFor(() => expect(hostCalls).toContain('POST /api/v1/host/pilots/pilot-2/abandon'));
  });
});

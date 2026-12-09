import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { BoardApp } from '../board/BoardApp';
import { ControllerApp } from '../controller/ControllerApp';
import { HostApp } from '../host/HostApp';
import { CockpitClient, loadSavedSession, saveSession } from '../shared/client';
import type {
  AutosaveStatus,
  RaceView,
  RoomSnapshot,
  ServerInfo,
  TrackDefinition,
  WsServerFrame,
} from '../shared/protocol';

class MockWS {
  static instances: MockWS[] = [];
  readyState = 0;
  sent: string[] = [];
  onopen: (() => void) | null = null;
  onmessage: ((ev: { data: string }) => void) | null = null;
  onclose: ((ev: { code: number }) => void) | null = null;
  onerror: ((ev: unknown) => void) | null = null;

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

const minimalTrack: TrackDefinition = {
  schemaVersion: 1,
  id: 'oval-teste',
  name: 'Oval de Teste',
  version: '1.0.0',
  orientation: 'flat-top',
  defaultLaps: 5,
  restartCutoffWeatherPoint: 2,
  cells: [
    { q: 0, r: 0, surface: 'track' },
    { q: 1, r: 0, surface: 'track' },
    { q: 2, r: 0, surface: 'track' },
    { q: 3, r: 0, surface: 'track' },
    { q: 4, r: 0, surface: 'track' },
    { q: 5, r: 0, surface: 'track' },
    { q: 3, r: -1, surface: 'pit' },
  ],
  barriers: [],
  finishEdges: [{ from: { q: 4, r: 0 }, to: { q: 5, r: 0 } }],
  grid: [
    { position: 1, q: 4, r: 0, direction: 0 },
    { position: 2, q: 3, r: 0, direction: 0 },
    { position: 3, q: 2, r: 0, direction: 0 },
    { position: 4, q: 1, r: 0, direction: 0 },
    { position: 5, q: 0, r: 0, direction: 0 },
    { position: 6, q: 5, r: 0, direction: 0 },
  ],
  weatherPoints: [
    { number: 1, hexes: [{ q: 5, r: 0 }] },
    { number: 2, hexes: [{ q: 4, r: 0 }] },
    { number: 3, hexes: [{ q: 3, r: 0 }] },
    { number: 4, hexes: [{ q: 2, r: 0 }] },
    { number: 5, hexes: [{ q: 1, r: 0 }] },
    { number: 6, hexes: [{ q: 0, r: 0 }] },
  ],
};

function makeSeatClaimRoom(overrides: Partial<RoomSnapshot> = {}): RoomSnapshot {
  const race: RaceView = {
    phase: 'paused',
    subphase: '',
    round: 3,
    turnOrder: ['pilot-1', 'pilot-2'],
    activeIndex: 0,
    activePilotId: '',
    leaderLap: 2,
    restartCount: 0,
    restartWindowOpen: false,
    weather: {
      sunCount: 6,
      rainCount: 4,
      sunPct: 60,
      rainPct: 40,
      currentWeather: 'sun',
      activeWeatherPoint: 2,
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
        r: 0,
        direction: 0,
        gear: 2,
        vl: 6,
        limiterGear: null,
        tireMismatch: false,
        status: 'racing',
        tireType: 'slick',
        wear: { suspension: 1, tires: 1, spoiler: 0, brakes: 0 },
        reserveCar: true,
        lap: 2,
        started: true,
        progress: 0.3,
      },
      {
        pilotId: 'pilot-2',
        name: 'Alain',
        color: 'red',
        gridPosition: 2,
        position: 2,
        q: 4,
        r: 0,
        direction: 0,
        gear: 1,
        vl: 6,
        limiterGear: null,
        tireMismatch: false,
        status: 'racing',
        tireType: 'slick',
        wear: { suspension: 0, tires: 0, spoiler: 0, brakes: 0 },
        reserveCar: true,
        lap: 1,
        started: true,
        progress: 0.9,
      },
      {
        pilotId: 'pilot-3',
        name: 'Nelson',
        color: 'blue',
        gridPosition: 3,
        position: 3,
        q: 2,
        r: 0,
        direction: 0,
        gear: 0,
        vl: 6,
        limiterGear: null,
        tireMismatch: false,
        status: 'abandoned',
        tireType: 'rain',
        wear: { suspension: 10, tires: 2, spoiler: 1, brakes: 0 },
        reserveCar: false,
        lap: 1,
        started: true,
        progress: 0.4,
        abandonOrder: 1,
      },
    ],
    standings: [
      { position: 1, pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', gridPosition: 1, lap: 2, status: 'racing' },
      { position: 2, pilotId: 'pilot-2', name: 'Alain', color: 'red', gridPosition: 2, lap: 1, status: 'racing' },
      { position: 3, pilotId: 'pilot-3', name: 'Nelson', color: 'blue', gridPosition: 3, lap: 1, status: 'abandoned', abandonOrder: 1 },
    ],
  };

  return {
    protocolVersion: 1,
    seq: 12,
    phase: 'seat_claim',
    trackId: 'oval-teste',
    trackName: 'Oval de Teste',
    trackHash: 'a'.repeat(64),
    settings: {
      totalLaps: 5,
      weatherDeck: { sun: 6, rain: 6 },
      maxTurnAngleDeg: 60,
      turnOrder: 'fixed',
      finishRule: 'all_finish',
    },
    pilots: [
      { id: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: false, seatClaimed: false },
      { id: 'pilot-2', name: 'Alain', color: 'red', connected: true, seatClaimed: true },
      { id: 'pilot-3', name: 'Nelson', color: 'blue', connected: false, seatClaimed: false },
    ],
    race,
    ...overrides,
  };
}

function makeServerInfo(isLoopback: boolean): ServerInfo {
  return {
    app: 'cockpit-digital',
    version: '0.1.0',
    protocolVersion: 1,
    lanUrls: ['http://192.168.1.50:8080'],
    playUrl: 'http://192.168.1.50:8080/play',
    activeIp: '192.168.1.50',
    port: 8080,
    offline: false,
    isLoopback,
    uiSlots: { board: 'official', controller: 'official' },
  };
}

function jsonResponse(body: unknown, status = 200, headers: Record<string, string> = {}): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json', ...headers },
  });
}

describe('Arquivo de Partida, Auto-save e Retomada de Assentos (#21)', () => {
  beforeEach(() => {
    MockWS.instances = [];
    localStorage.clear();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('Painel de Controle (/play): transitions connected phone automatically to Retomada de Assentos on SAVE_LOADED and claims active seat', async () => {
    saveSession({ pilotId: 'old-pilot', token: 'old-token-1234567890' });
    const seatClaimRoom = makeSeatClaimRoom();

    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.endsWith('/api/v1/room')) {
        return jsonResponse(seatClaimRoom);
      }
      if (url.endsWith('/api/v1/session/claim') && init?.method === 'POST') {
        const body = JSON.parse(String(init.body)) as { pilotId: string };
        expect(body.pilotId).toBe('pilot-1');
        return jsonResponse({
          pilotId: 'pilot-1',
          token: 'new-claimed-token-999999',
          pilot: { id: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true, seatClaimed: true },
        });
      }
      return new Response(null, { status: 404 });
    });

    const client = new CockpitClient({ fetchImpl: fetchMock as unknown as typeof fetch });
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
        type: 'error',
        error: {
          code: 'SAVE_LOADED',
          message: 'Um Arquivo de Partida foi carregado pelo Anfitrião. Reivindique seu carro na Retomada de Assentos.',
        },
      });
      ws.receive({
        type: 'state_update',
        seq: 12,
        room: seatClaimRoom,
        events: [{ type: 'save_loaded', phase: 'seat_claim', trackId: 'oval-teste', trackName: 'Oval de Teste' }],
      });
    });

    // Old token cleared automatically & Retomada de Assentos shown.
    expect(loadSavedSession()).toBeNull();
    expect(await screen.findByRole('heading', { name: /Retomada de Assentos/i })).toBeInTheDocument();

    // Abandoned car Nelson is shown as informative and NOT claimable.
    expect(screen.getByText('Nelson · Willano')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Nelson/i })).not.toBeInTheDocument();
    // Seats are identified as "Piloto · Equipe".
    expect(screen.getByText('Ayrton · Renoude')).toBeInTheDocument();

    // Claim active unclaimed car Ayrton.
    const claimBtn = screen.getByRole('button', { name: /Reivindicar.*Ayrton/i });
    fireEvent.click(claimBtn);

    await waitFor(() => {
      expect(loadSavedSession()?.pilotId).toBe('pilot-1');
      expect(loadSavedSession()?.token).toBe('new-claimed-token-999999');
    });
    expect(await screen.findAllByText(/Assento reivindicado/i)).not.toHaveLength(0);
  });

  it('Tabuleiro (/): shows Lobby auto-save recovery on localhost and Retomada de Assentos overlay with host resume', async () => {
    const autosaveAvailable: AutosaveStatus = {
      available: true,
      corrupt: false,
      storageDegraded: false,
      usingFallbackDir: false,
      summary: {
        trackId: 'oval-teste',
        trackName: 'Oval de Teste',
        savedAt: '2026-12-08T20:00:00Z',
        phase: 'racing',
        round: 3,
        leaderLap: 2,
        totalLaps: 5,
        pilotCount: 3,
        activePilotCount: 2,
        integrityStatus: 'valid',
      },
    };
    const lobbyRoom: RoomSnapshot = {
      protocolVersion: 1,
      seq: 1,
      phase: 'lobby',
      trackId: 'oval-teste',
      trackName: 'Oval de Teste',
      trackHash: 'a'.repeat(64),
      settings: {
        totalLaps: 5,
        weatherDeck: { sun: 6, rain: 6 },
        maxTurnAngleDeg: 60,
        turnOrder: 'fixed',
        finishRule: 'all_finish',
      },
      pilots: [],
      race: null,
    };
    const seatClaimAllClaimed = makeSeatClaimRoom({
      pilots: [
        { id: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true, seatClaimed: true },
        { id: 'pilot-2', name: 'Alain', color: 'red', connected: true, seatClaimed: true },
        { id: 'pilot-3', name: 'Nelson', color: 'blue', connected: false, seatClaimed: false },
      ],
    });

    let resumeCalled = false;
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.endsWith('/api/v1/info')) return jsonResponse(makeServerInfo(true));
      if (url.endsWith('/api/v1/room')) return jsonResponse(lobbyRoom);
      if (url.endsWith('/api/v1/track')) return jsonResponse({ trackHash: 'a'.repeat(64), track: minimalTrack });
      if (url.endsWith('/api/v1/host/status')) return jsonResponse({ canUndo: false, undoDepth: 0, autosave: autosaveAvailable });
      if (url.endsWith('/api/v1/host/autosave') && (!init?.method || init.method === 'GET')) {
        return jsonResponse(autosaveAvailable);
      }
      if (url.endsWith('/api/v1/host/autosave/resume') && init?.method === 'POST') {
        return jsonResponse({
          room: seatClaimAllClaimed,
          integrity: { status: 'valid', actualDigest: 'b'.repeat(64) },
        });
      }
      if (url.endsWith('/api/v1/host/resume') && init?.method === 'POST') {
        resumeCalled = true;
        return jsonResponse({ ...seatClaimAllClaimed, phase: 'racing' });
      }
      return new Response(null, { status: 404 });
    });

    const client = new CockpitClient({ fetchImpl: fetchMock as unknown as typeof fetch });
    render(
      <BoardApp
        client={client}
        wsUrl="ws://localhost:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    const recoverBtn = await screen.findByRole('button', { name: /Retomar última corrida interrompida/i });
    fireEvent.click(recoverBtn);

    // Enters Retomada de Assentos central overlay with all active seats ready (Nelson is abandoned/informative).
    expect(await screen.findByText(/Retomada de Assentos/i)).toBeInTheDocument();
    const resumeRaceBtn = screen.getByRole('button', { name: /Retomar Corrida/i });
    expect(resumeRaceBtn).not.toBeDisabled();
    fireEvent.click(resumeRaceBtn);

    await waitFor(() => expect(resumeCalled).toBe(true));
  });

  it('Tela do Anfitrião (/host): supports save export, active-race load confirmation, discreet checksum warning, and seat release', async () => {
    const activeRaceRoom = makeSeatClaimRoom({ phase: 'racing' });
    const loadedSeatClaim = makeSeatClaimRoom({ seq: 20 });

    let loadCalled = false;
    let releasedPilotId = '';
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.endsWith('/api/v1/info')) return jsonResponse(makeServerInfo(true));
      if (url.endsWith('/api/v1/room')) return jsonResponse(activeRaceRoom);
      if (url.endsWith('/api/v1/host/status')) return jsonResponse({ canUndo: false, undoDepth: 0 });
      if (url.endsWith('/api/v1/host/tracks')) return jsonResponse({ activeTrackId: 'oval-teste', tracks: [], invalidTracks: [] });
      if (url.endsWith('/api/v1/host/uis')) return jsonResponse({ slots: { board: 'official', controller: 'official' }, packs: [], invalidPacks: [] });
      if (url.endsWith('/api/v1/events?sinceSeq=0')) return jsonResponse({ currentSeq: 12, oldestSeq: 1, truncated: false, transitions: [] });
      if (url.endsWith('/api/v1/host/autosave')) {
        return jsonResponse({ available: false, corrupt: false, storageDegraded: false, usingFallbackDir: false });
      }
      if (url.endsWith('/api/v1/host/save/load') && init?.method === 'POST') {
        loadCalled = true;
        return jsonResponse({
          room: loadedSeatClaim,
          integrity: {
            status: 'mismatch',
            expectedDigest: 'c'.repeat(64),
            actualDigest: 'd'.repeat(64),
            warning: 'Aviso: o checksum SHA-256 informativo deste Arquivo de Partida diverge do conteúdo.',
          },
        });
      }
      if (url.includes('/api/v1/host/pilots/') && init?.method === 'DELETE') {
        releasedPilotId = url.split('/').pop() ?? '';
        return new Response(null, { status: 204 });
      }
      return new Response(null, { status: 404 });
    });

    const client = new CockpitClient({ fetchImpl: fetchMock as unknown as typeof fetch });
    render(
      <HostApp
        client={client}
        wsUrl="ws://localhost:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    expect(await screen.findByRole('button', { name: /Exportar Arquivo de Partida/i })).toBeInTheDocument();

    // Selecting a *.save.json file while race is active MUST ask confirmation before uploading!
    const fileInput = screen.getByLabelText(/Carregar Arquivo de Partida/i);
    const saveFile = new File(['{"schemaVersion":1}'], 'campeonato.save.json', {
      type: 'application/json',
    });
    fireEvent.change(fileInput, { target: { files: [saveFile] } });

    expect(loadCalled).toBe(false);
    const confirmLoadBtn = await screen.findByRole('button', { name: /Confirmar Carregamento/i });
    fireEvent.click(confirmLoadBtn);

    await waitFor(() => expect(loadCalled).toBe(true));
    expect(await screen.findByText(/checksum SHA-256 informativo/i)).toBeInTheDocument();

    // Now in seat_claim, Host can release Alain's claimed seat!
    const releaseBtn = await screen.findByRole('button', { name: /Desvincular/i });
    fireEvent.click(releaseBtn);
    await waitFor(() => expect(releasedPilotId).toBe('pilot-2'));
  });

  it('Painel de Controle (/play): renders read-only podium standings when a finished save is loaded', async () => {
    const finishedRoom = makeSeatClaimRoom({
      phase: 'finished',
      race: {
        ...makeSeatClaimRoom().race!,
        phase: 'finished',
      },
    });
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      if (String(input).endsWith('/api/v1/room')) return jsonResponse(finishedRoom);
      return new Response(null, { status: 404 });
    });
    const client = new CockpitClient({ fetchImpl: fetchMock as unknown as typeof fetch });
    render(
      <ControllerApp
        client={client}
        wsUrl="ws://localhost:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );
    expect(await screen.findByRole('heading', { name: /Corrida Encerrada/i })).toBeInTheDocument();
    expect(screen.getByText(/somente leitura/i)).toBeInTheDocument();
  });

  it('Tabuleiro (/): displays corrupt auto-save warning with discard button on localhost and hides host save controls on LAN', async () => {
    const corruptStatus: AutosaveStatus = {
      available: false,
      corrupt: true,
      storageDegraded: false,
      usingFallbackDir: false,
      corruptError: 'O arquivo autosave.save.json está corrompido.',
    };
    const lobbyRoom: RoomSnapshot = {
      protocolVersion: 1,
      seq: 1,
      phase: 'lobby',
      trackId: 'oval-teste',
      trackName: 'Oval de Teste',
      trackHash: 'a'.repeat(64),
      settings: {
        totalLaps: 5,
        weatherDeck: { sun: 6, rain: 6 },
        maxTurnAngleDeg: 60,
        turnOrder: 'fixed',
        finishRule: 'all_finish',
      },
      pilots: [],
      race: null,
    };

    let discardCalled = false;
    const localhostFetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.endsWith('/api/v1/info')) return jsonResponse(makeServerInfo(true));
      if (url.endsWith('/api/v1/room')) return jsonResponse(lobbyRoom);
      if (url.endsWith('/api/v1/track')) return jsonResponse({ trackHash: 'a'.repeat(64), track: minimalTrack });
      if (url.endsWith('/api/v1/host/autosave') && init?.method === 'DELETE') {
        discardCalled = true;
        return jsonResponse({ available: false, corrupt: false, storageDegraded: false, usingFallbackDir: false });
      }
      if (url.endsWith('/api/v1/host/autosave')) return jsonResponse(corruptStatus);
      return new Response(null, { status: 404 });
    });

    const { unmount } = render(
      <BoardApp
        client={new CockpitClient({ fetchImpl: localhostFetch as unknown as typeof fetch })}
        wsUrl="ws://localhost:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    const discardBtn = await screen.findByRole('button', { name: /Descartar auto-save corrompido/i });
    fireEvent.click(discardBtn);
    await waitFor(() => expect(discardCalled).toBe(true));
    unmount();

    // Verify LAN spectator NEVER sees auto-save or host controls.
    const lanFetch = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.endsWith('/api/v1/info')) return jsonResponse(makeServerInfo(false));
      if (url.endsWith('/api/v1/room')) return jsonResponse(lobbyRoom);
      if (url.endsWith('/api/v1/track')) return jsonResponse({ trackHash: 'a'.repeat(64), track: minimalTrack });
      return new Response(null, { status: 404 });
    });
    render(
      <BoardApp
        client={new CockpitClient({ fetchImpl: lanFetch as unknown as typeof fetch })}
        wsUrl="ws://192.168.1.50:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );
    expect(await screen.findByText(/Aguardando Pilotos/i)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Descartar auto-save/i })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Anfitrião/i })).not.toBeInTheDocument();
  });
});

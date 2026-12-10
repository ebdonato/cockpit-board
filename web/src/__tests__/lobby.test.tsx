import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { BoardApp } from '../board/BoardApp';
import { ControllerApp } from '../controller/ControllerApp';
import { ApiError, CockpitClient, saveSession } from '../shared/client';
import type {
  HostTracksResponse,
  RoomSnapshot,
  ServerInfo,
  TrackDefinition,
  WsServerFrame,
} from '../shared/protocol';
import { NEW_EQUIPE_PILOTS } from './fixtures/newEquipePilots';

const repoRoot = resolve(__dirname, '..', '..', '..');
const interlagosTrack = JSON.parse(
  readFileSync(resolve(repoRoot, 'tracks', 'interlagos.track.json'), 'utf8'),
) as TrackDefinition;
const monzaTrack = JSON.parse(
  readFileSync(resolve(repoRoot, 'testdata', 'contracts', 'track', 'valid', 'monza-pointy.json'), 'utf8'),
) as TrackDefinition;

class MockWS {
  static instances: MockWS[] = [];
  readonly url: string;
  readyState = 0;
  sent: string[] = [];
  onopen: (() => void) | null = null;
  onmessage: ((ev: { data: string }) => void) | null = null;
  onclose: ((ev: { code: number }) => void) | null = null;
  onerror: (() => void) | null = null;

  constructor(url: string) {
    this.url = url;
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

function makeRoom(overrides: Partial<RoomSnapshot> = {}): RoomSnapshot {
  return {
    protocolVersion: 1,
    seq: 1,
    phase: 'lobby',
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
    race: null,
    ...overrides,
  };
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

describe('Tabuleiro (BoardApp) Lobby & Host Guard', () => {
  beforeEach(() => {
    MockWS.instances = [];
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('shows the four new Equipes in the Tabuleiro pilot list as "Piloto · Equipe"', async () => {
    const room = makeRoom({
      pilots: NEW_EQUIPE_PILOTS,
    });
    const client = new CockpitClient({
      fetchImpl: vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url.endsWith('/api/v1/info')) {
          return new Response(JSON.stringify(makeInfo(false)), { status: 200 });
        }
        if (url.endsWith('/api/v1/track')) {
          return new Response(
            JSON.stringify({ trackHash: 'a'.repeat(64), track: interlagosTrack }),
            { status: 200 },
          );
        }
        return new Response(JSON.stringify(room), { status: 200 });
      }) as unknown as typeof fetch,
    });

    render(
      <BoardApp
        client={client}
        wsUrl="ws://192.168.1.25:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    expect((await screen.findAllByText('Jim · Lutus')).length).toBeGreaterThanOrEqual(1);
    expect(screen.getAllByText('Graham · Purple Cow').length).toBeGreaterThanOrEqual(1);
    expect(screen.getAllByText('Jackie · Maria Chave').length).toBeGreaterThanOrEqual(1);
    expect(screen.getAllByText('Jochen · Alpino').length).toBeGreaterThanOrEqual(1);
  });

  it('invites Pilotos to scan the QR code and pick their name and Equipe when the Lobby is empty', async () => {
    const client = new CockpitClient({
      fetchImpl: vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url.endsWith('/api/v1/info')) {
          return new Response(JSON.stringify(makeInfo(false)), { status: 200 });
        }
        if (url.endsWith('/api/v1/track')) {
          return new Response(
            JSON.stringify({ trackHash: 'a'.repeat(64), track: interlagosTrack }),
            { status: 200 },
          );
        }
        return new Response(JSON.stringify(makeRoom({ pilots: [] })), { status: 200 });
      }) as unknown as typeof fetch,
    });

    render(
      <BoardApp
        client={client}
        wsUrl="ws://192.168.1.25:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    expect(
      await screen.findByText(/Escaneie o QR code ao lado para escolher seu nome e Equipe\./),
    ).toBeInTheDocument();
  });

  it('shows QR code, LAN URL, live SVG board, rules and pilots with status, and hides host controls on LAN', async () => {
    const client = new CockpitClient({
      fetchImpl: vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url.endsWith('/api/v1/info')) {
          return new Response(JSON.stringify(makeInfo(false)), { status: 200 });
        }
        if (url.endsWith('/api/v1/track')) {
          return new Response(
            JSON.stringify({ trackHash: 'a'.repeat(64), track: interlagosTrack }),
            { status: 200 },
          );
        }
        return new Response(JSON.stringify(makeRoom()), { status: 200 });
      }) as unknown as typeof fetch,
    });

    const { container } = render(
      <BoardApp
        client={client}
        wsUrl="ws://192.168.1.25:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    await screen.findByText('http://192.168.1.25:8080/play');
    expect(screen.getByRole('img', { name: /QR code/i })).toBeInTheDocument();
    await waitFor(() => {
      expect(container.querySelector('svg[data-track-id="interlagos-f1"]')).not.toBeNull();
    });
    expect(screen.getAllByText('Ayrton · Renoude').length).toBeGreaterThanOrEqual(1);
    expect(screen.getAllByText('Alain · Ferraro').length).toBeGreaterThanOrEqual(1);
    expect(screen.getByText('Conectado')).toBeInTheDocument();
    expect(screen.getByText('Desconectado')).toBeInTheDocument();

    // Host controls MUST NOT exist in DOM when accessed from LAN
    expect(screen.queryByRole('button', { name: /Anfitrião/i })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Remover/i })).not.toBeInTheDocument();
    expect(screen.queryByLabelText(/Selecionar Pista/i)).not.toBeInTheDocument();
  });

  it('allows host on localhost to adjust settings, select discovered tracks, see invalid diagnostics, upload a track, and remove a pilot in Lobby', async () => {
    const updateSettingsSpy = vi.fn(async () => ({
      totalLaps: 10,
      weatherDeck: { sun: 6, rain: 6 },
      maxTurnAngleDeg: 60 as const,
      turnOrder: 'fixed' as const,
      finishRule: 'all_finish' as const,
    }));
    const removePilotSpy = vi.fn(async () => undefined);
    const hostTracksPayload: HostTracksResponse = {
      activeTrackId: 'interlagos-f1',
      tracks: [
        {
          id: 'interlagos-f1',
          name: 'Interlagos (Grow F-1)',
          version: '1.0.0',
          orientation: 'flat-top',
          defaultLaps: 7,
          cellCount: 242,
          pitCount: 20,
          oilCount: 8,
          hash: 'a'.repeat(64),
          source: 'embedded',
        },
        {
          id: 'monza-pointy-custom',
          name: 'Monza Custom',
          version: '1.0.0',
          orientation: 'pointy-top',
          defaultLaps: 7,
          cellCount: 186,
          pitCount: 25,
          oilCount: 5,
          hash: 'b'.repeat(64),
          source: 'directory',
          fileName: 'monza.track.json',
        },
      ],
      invalidTracks: [
        {
          fileName: 'quebrada.track.json',
          errors: [
            {
              code: 'FINISH_EDGES_INCOMPLETE_CUT',
              message: 'A Linha de Chegada não forma um corte completo da Pista.',
              element: 'finishEdges',
            },
          ],
        },
      ],
    };
    const selectTrackSpy = vi.fn(async (_trackId: string) =>
      makeRoom({
        seq: 2,
        trackId: 'monza-pointy-custom',
        trackName: 'Monza Custom',
        trackHash: 'b'.repeat(64),
      }),
    );
    const uploadTrackSpy = vi.fn(async () => {
      throw new ApiError(400, 'INVALID_TRACK', 'A Pista enviada contém erros de validação e foi rejeitada.', {
        errors: [
          {
            code: 'PIT_NOT_CONTIGUOUS',
            message: 'Os Boxes devem formar um único componente contíguo.',
            coord: { q: 2, r: 5 },
          },
        ],
      });
    });

    let currentTrack = interlagosTrack;
    let currentHash = 'a'.repeat(64);

    const client = new CockpitClient({
      fetchImpl: vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url.endsWith('/api/v1/info')) {
          return new Response(JSON.stringify(makeInfo(true)), { status: 200 });
        }
        if (url.endsWith('/api/v1/track')) {
          return new Response(JSON.stringify({ trackHash: currentHash, track: currentTrack }), {
            status: 200,
          });
        }
        if (url.endsWith('/api/v1/host/tracks')) {
          return new Response(JSON.stringify(hostTracksPayload), { status: 200 });
        }
        return new Response(JSON.stringify(makeRoom()), { status: 200 });
      }) as unknown as typeof fetch,
    });
    client.updateHostSettings = updateSettingsSpy;
    client.removeHostPilot = removePilotSpy;
    client.selectHostTrack = async (id: string) => {
      currentTrack = monzaTrack;
      currentHash = 'b'.repeat(64);
      return selectTrackSpy(id);
    };
    client.uploadHostTrack = uploadTrackSpy;

    const { container } = render(
      <BoardApp
        client={client}
        wsUrl="ws://localhost:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    const hostToggle = await screen.findByRole('button', { name: /Anfitrião/i });
    fireEvent.click(hostToggle);

    // Invalid file diagnostic from tracks/ is shown cleanly in PT-BR
    await screen.findByText(/quebrada\.track\.json/i);
    expect(screen.getByText(/FINISH_EDGES_INCOMPLETE_CUT/)).toBeInTheDocument();

    // Host selects Monza -> calls selectHostTrack and updates rendered SVG board
    const trackSelect = await screen.findByLabelText(/Selecionar Pista/i);
    fireEvent.change(trackSelect, { target: { value: 'monza-pointy-custom' } });
    await waitFor(() => {
      expect(selectTrackSpy).toHaveBeenCalledWith('monza-pointy-custom');
      expect(container.querySelector('svg[data-track-id="monza-pointy-custom"]')).not.toBeNull();
    });

    // Host uploads an invalid track file -> structured PT-BR validation error displayed
    const fileInput = screen.getByLabelText(/Enviar arquivo de Pista/i);
    const badFile = new File(['{"schemaVersion":1}'], 'invalida.track.json', {
      type: 'application/json',
    });
    fireEvent.change(fileInput, { target: { files: [badFile] } });
    await screen.findByText(/PIT_NOT_CONTIGUOUS/);
    expect(screen.getByText(/Os Boxes devem formar um único componente contíguo/i)).toBeInTheDocument();

    const lapsInput = await screen.findByLabelText(/Total de voltas/i);
    fireEvent.change(lapsInput, { target: { value: '10' } });
    fireEvent.click(screen.getByRole('button', { name: /Aplicar configurações/i }));

    await waitFor(() => {
      expect(updateSettingsSpy).toHaveBeenCalledWith(expect.objectContaining({ totalLaps: 10 }));
    });

    const removeButtons = screen.getAllByRole('button', { name: /Remover/i });
    fireEvent.click(removeButtons[0]);
    await waitFor(() => {
      expect(removePilotSpy).toHaveBeenCalledWith('pilot-1');
    });
  });
});

describe('Painel de Controle (ControllerApp) Lobby, Reconnect & Late Visitor', () => {
  beforeEach(() => {
    localStorage.clear();
    MockWS.instances = [];
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('lets a new pilot join with an available color, edit profile, and unlink device', async () => {
    const room = makeRoom({
      pilots: [{ id: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true, seatClaimed: true }],
    });
    const joinSpy = vi.fn(async () => ({
      pilotId: 'pilot-2',
      token: 'tok-pilot-2-abcdef123456',
      pilot: { id: 'pilot-2', name: 'Rubens', color: 'green' as const, connected: true, seatClaimed: true },
    }));
    const patchSpy = vi.fn(async () => ({
      id: 'pilot-2',
      name: 'Barrichello',
      color: 'blue' as const,
      connected: true,
      seatClaimed: true,
    }));
    const deleteSpy = vi.fn(async () => undefined);

    const client = new CockpitClient({
      fetchImpl: vi.fn(async () => new Response(JSON.stringify(room), { status: 200 })) as unknown as typeof fetch,
    });
    client.joinSession = joinSpy;
    client.updatePilotProfile = patchSpy;
    client.deleteSession = deleteSpy;

    render(
      <ControllerApp
        client={client}
        wsUrl="ws://192.168.1.25:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    // Renoude (yellow) is already taken by Ayrton -> button disabled
    const renoudeBtn = await screen.findByRole('button', { name: 'Renoude' });
    expect(renoudeBtn).toBeDisabled();

    fireEvent.change(screen.getByLabelText(/Nome do Piloto/i), { target: { value: 'Rubens' } });
    fireEvent.click(screen.getByRole('button', { name: 'Jaguatirica' }));
    fireEvent.click(screen.getByRole('button', { name: /Entrar na Sala/i }));

    await waitFor(() => {
      expect(joinSpy).toHaveBeenCalledWith({ name: 'Rubens', color: 'green' });
    });

    // Now in joined Lobby state -> can edit profile & unlink device
    const editInput = await screen.findByLabelText(/Nome do Piloto/i);
    fireEvent.change(editInput, { target: { value: 'Barrichello' } });
    fireEvent.click(screen.getByRole('button', { name: 'Willano' }));
    fireEvent.click(screen.getByRole('button', { name: /Salvar alterações/i }));

    await waitFor(() => {
      expect(patchSpy).toHaveBeenCalledWith('tok-pilot-2-abcdef123456', {
        name: 'Barrichello',
        color: 'blue',
      });
    });

    fireEvent.click(screen.getByRole('button', { name: /Desvincular aparelho/i }));
    await waitFor(() => {
      expect(deleteSpy).toHaveBeenCalledWith('tok-pilot-2-abcdef123456');
    });
    expect(localStorage.getItem('cockpit.pilotSession.v1')).toBeNull();
  });

  function renderJoinPicker(pilots: RoomSnapshot['pilots']) {
    const client = new CockpitClient({
      fetchImpl: vi.fn(
        async () => new Response(JSON.stringify(makeRoom({ pilots })), { status: 200 }),
      ) as unknown as typeof fetch,
    });
    render(
      <ControllerApp
        client={client}
        wsUrl="ws://192.168.1.25:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );
  }

  it('lists the Equipes by name in canonical order and pre-selects Ferraro in an empty Lobby', async () => {
    renderJoinPicker([]);

    const picker = await screen.findByRole('group', { name: 'Equipe' });
    const buttons = within(picker).getAllByRole('button');
    expect(buttons.map((b) => b.getAttribute('aria-label'))).toEqual([
      'Ferraro',
      'Willano',
      'Renoude',
      'Mequiloren',
      'Lutus',
      'Raza',
      'Purple Cow',
      'Maria Chave',
      'Alpino',
      'Jaguatirica',
      'Merelles',
    ]);
    await waitFor(() => {
      expect(within(picker).getByRole('button', { name: 'Ferraro' })).toHaveAttribute('aria-pressed', 'true');
    });
  });

  it('pre-selects the first free Equipe and disables taken ones', async () => {
    renderJoinPicker([
      { id: 'pilot-1', name: 'Ayrton', color: 'red', connected: true, seatClaimed: true },
      { id: 'pilot-2', name: 'Alain', color: 'blue', connected: true, seatClaimed: true },
    ]);

    const picker = await screen.findByRole('group', { name: 'Equipe' });
    await waitFor(() => {
      expect(within(picker).getByRole('button', { name: 'Renoude' })).toHaveAttribute('aria-pressed', 'true');
    });
    expect(within(picker).getByRole('button', { name: 'Ferraro' })).toBeDisabled();
    expect(within(picker).getByRole('button', { name: 'Willano' })).toBeDisabled();
    expect(within(picker).getByRole('button', { name: 'Mequiloren' })).toBeEnabled();
  });

  it('pre-selects Lutus when the four Equipes before it are taken, and disables taken new Equipes', async () => {
    renderJoinPicker([
      { id: 'pilot-1', name: 'Ayrton', color: 'red', connected: true, seatClaimed: true },
      { id: 'pilot-2', name: 'Alain', color: 'blue', connected: true, seatClaimed: true },
      { id: 'pilot-3', name: 'Nelson', color: 'yellow', connected: true, seatClaimed: true },
      { id: 'pilot-4', name: 'Nigel', color: 'orange', connected: true, seatClaimed: true },
      { id: 'pilot-5', name: 'Graham', color: 'purple', connected: true, seatClaimed: true },
    ]);

    const picker = await screen.findByRole('group', { name: 'Equipe' });
    await waitFor(() => {
      expect(within(picker).getByRole('button', { name: 'Lutus' })).toHaveAttribute('aria-pressed', 'true');
    });
    expect(within(picker).getByRole('button', { name: 'Purple Cow' })).toBeDisabled();
    expect(within(picker).getByRole('button', { name: 'Maria Chave' })).toBeEnabled();
    expect(within(picker).getByRole('button', { name: 'Alpino' })).toBeEnabled();
    // Painel lists the Sala's Pilotos as "Piloto · Equipe", new Equipes included.
    expect(screen.getByText('Graham · Purple Cow')).toBeInTheDocument();
  });

  it('shows the new Equipes on the Painel pilot list', async () => {
    renderJoinPicker([
      { id: 'pilot-1', name: 'Jim', color: 'black', connected: true, seatClaimed: true },
      { id: 'pilot-2', name: 'Jackie', color: 'pink', connected: true, seatClaimed: true },
      { id: 'pilot-3', name: 'Jochen', color: 'brown', connected: true, seatClaimed: true },
      { id: 'pilot-4', name: 'Juan', color: 'gray', connected: true, seatClaimed: true },
    ]);

    expect(await screen.findByText('Jim · Lutus')).toBeInTheDocument();
    expect(screen.getByText('Jackie · Maria Chave')).toBeInTheDocument();
    expect(screen.getByText('Jochen · Alpino')).toBeInTheDocument();
    expect(screen.getByText('Juan · Merelles')).toBeInTheDocument();
  });

  it('auto-reconnects using saved localStorage token via WS post-connect auth', async () => {
    saveSession({ pilotId: 'pilot-1', token: 'saved-token-1234567890' });
    const room = makeRoom();
    const client = new CockpitClient({
      fetchImpl: vi.fn(async () => new Response(JSON.stringify(room), { status: 200 })) as unknown as typeof fetch,
    });

    render(
      <ControllerApp
        client={client}
        wsUrl="ws://192.168.1.25:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    await waitFor(() => expect(MockWS.instances).toHaveLength(1));
    const ws = MockWS.instances[0];
    act(() => {
      ws.open();
    });
    expect(ws.sent).toEqual([JSON.stringify({ type: 'auth', token: 'saved-token-1234567890' })]);

    act(() => {
      ws.receive({
        type: 'snapshot',
        room,
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
      });
    });

    await screen.findByRole('button', { name: /Desvincular aparelho/i });
    expect(screen.getByDisplayValue('Ayrton')).toBeInTheDocument();
  });

  it('shows late visitor screen "Corrida em andamento" with link to Tabuleiro when room is not in Lobby', async () => {
    const racingRoom = makeRoom({ phase: 'racing' });
    const client = new CockpitClient({
      fetchImpl: vi.fn(async () => new Response(JSON.stringify(racingRoom), { status: 200 })) as unknown as typeof fetch,
    });

    render(
      <ControllerApp
        client={client}
        wsUrl="ws://192.168.1.25:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    await screen.findByText(/Corrida em andamento/i);
    const boardLink = screen.getByRole('link', { name: 'Abrir Tabuleiro' });
    expect(boardLink).toHaveAttribute('href', '/');
  });

  it('synchronizes pilot session live across open browser tabs via storage events (US #18)', async () => {
    const room = makeRoom();
    const client = new CockpitClient({
      fetchImpl: vi.fn(async () => new Response(JSON.stringify(room), { status: 200 })) as unknown as typeof fetch,
    });

    render(
      <ControllerApp
        client={client}
        wsUrl="ws://192.168.1.25:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    // Tab initially unauthenticated -> connects anonymously
    await waitFor(() => expect(MockWS.instances).toHaveLength(1));
    expect(screen.getByRole('button', { name: /Entrar na Sala/i })).toBeInTheDocument();

    // Another tab joins/claims a session and writes to localStorage
    const crossTabSession = JSON.stringify({ pilotId: 'pilot-1', token: 'cross-tab-token-999' });
    localStorage.setItem('cockpit.pilotSession.v1', crossTabSession);
    act(() => {
      window.dispatchEvent(
        new StorageEvent('storage', {
          key: 'cockpit.pilotSession.v1',
          newValue: crossTabSession,
          oldValue: null,
        }),
      );
    });

    // This tab immediately reconnects WS with the synchronized token
    await waitFor(() => expect(MockWS.instances).toHaveLength(2));
    const ws2 = MockWS.instances[1];
    act(() => {
      ws2.open();
    });
    expect(ws2.sent).toEqual([JSON.stringify({ type: 'auth', token: 'cross-tab-token-999' })]);

    act(() => {
      ws2.receive({
        type: 'snapshot',
        room,
        self: { pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true },
      });
    });
    await screen.findByRole('button', { name: /Desvincular aparelho/i });

    // Another tab leaves/unlinks and removes the key from localStorage
    localStorage.removeItem('cockpit.pilotSession.v1');
    act(() => {
      window.dispatchEvent(
        new StorageEvent('storage', {
          key: 'cockpit.pilotSession.v1',
          newValue: null,
          oldValue: crossTabSession,
        }),
      );
    });

    // This tab immediately clears session and returns to join screen
    await screen.findByRole('button', { name: /Entrar na Sala/i });
  });
});

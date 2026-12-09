import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { BoardApp } from '../board/BoardApp';
import { ControllerApp } from '../controller/ControllerApp';
import { HostApp } from '../host/HostApp';
import { CockpitClient } from '../shared/client';
import type {
  HostNetworkResponse,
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

  close(code = 1000) {
    this.readyState = 3;
    this.onclose?.({ code });
  }
}

function makeLobbyRoom(): RoomSnapshot {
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
    pilots: [{ id: 'pilot-1', name: 'Senna', color: 'yellow', connected: true, seatClaimed: true }],
    race: null,
  };
}

function makeActiveRaceRoom(): RoomSnapshot {
  return {
    ...makeLobbyRoom(),
    seq: 5,
    phase: 'racing',
    race: {
      phase: 'racing',
      subphase: '',
      round: 2,
      turnOrder: ['pilot-1'],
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
          name: 'Senna',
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
          wear: { suspension: 0, tires: 1, spoiler: 0, brakes: 0 },
          reserveCar: true,
          lap: 1,
          started: true,
          progress: 0.35,
        },
      ],
      standings: [
        {
          position: 1,
          pilotId: 'pilot-1',
          name: 'Senna',
          color: 'yellow',
          gridPosition: 1,
          lap: 1,
          status: 'racing',
        },
      ],
    },
  };
}

function makeInfo(overrides: Partial<ServerInfo> = {}): ServerInfo {
  return {
    app: 'cockpit-digital',
    version: '1.0.0',
    protocolVersion: 1,
    lanUrls: ['http://192.168.1.50:8080', 'http://10.0.0.15:8080'],
    playUrl: 'http://192.168.1.50:8080/play',
    activeIp: '192.168.1.50',
    port: 8080,
    offline: false,
    isLoopback: true,
    uiSlots: { board: 'official', controller: 'official' },
    ...overrides,
  };
}

function makeNetworkResponse(overrides: Partial<HostNetworkResponse> = {}): HostNetworkResponse {
  return {
    activeIp: '192.168.1.50',
    playUrl: 'http://192.168.1.50:8080/play',
    localPlayUrl: 'http://localhost:8080/play',
    lanUrls: ['http://192.168.1.50:8080', 'http://10.0.0.15:8080'],
    port: 8080,
    offline: false,
    manualOverride: false,
    ipLost: false,
    vpnDetected: true,
    vpnInterfaces: ['wg0'],
    vpnWarning: 'VPN ativa detectada (wg0). O Cockpit Digital priorizou a interface de rede local (LAN).',
    candidates: [
      { ip: '192.168.1.50', interfaceName: 'Wi-Fi', kind: 'lan', score: 125, recommended: true },
      { ip: '10.0.0.15', interfaceName: 'Ethernet', kind: 'lan', score: 100, recommended: false },
      { ip: '10.8.0.2', interfaceName: 'wg0', kind: 'vpn', score: -120, recommended: false },
    ],
    dataDir: 'C:\\Program Files\\Cockpit',
    effectiveDataDir: 'C:\\Users\\Anfitriao\\AppData\\Roaming\\cockpit-digital',
    usingFallbackDir: true,
    storageDegraded: false,
    ...overrides,
  };
}

function jsonResp(body: unknown, status = 200, headers: Record<string, string> = {}) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json', ...headers },
  });
}

describe('Rede Local (LAN), Modo Offline, Ajuda de Conexão e Encerramento Limpo (#23)', () => {
  beforeEach(() => {
    MockWS.instances = [];
    localStorage.clear();
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.useRealTimers();
  });

  it('HostApp (/host): displays VPN warning, effective fallback data dir, collapsible connection help, IP selector, refresh, and reinforced shutdown confirmation during active race', async () => {
    let networkState = makeNetworkResponse();
    const activeRoom = makeActiveRaceRoom();
    let shutdownCalled = false;
    let exportCalled = false;

    const fetchImpl: typeof fetch = vi.fn(async (input, init) => {
      const url = String(input);
      const method = (init?.method ?? 'GET').toUpperCase();

      if (url.endsWith('/api/v1/info')) return jsonResp(makeInfo());
      if (url.endsWith('/api/v1/room')) return jsonResp(activeRoom);
      if (url.endsWith('/api/v1/host/status')) return jsonResp({ canUndo: false, undoDepth: 0 });
      if (url.endsWith('/api/v1/host/tracks'))
        return jsonResp({ activeTrackId: 'interlagos-f1', tracks: [], invalidTracks: [] });
      if (url.endsWith('/api/v1/host/uis'))
        return jsonResp({ slots: { board: 'official', controller: 'official' }, packs: [], invalidPacks: [] });
      if (url.includes('/api/v1/events'))
        return jsonResp({ currentSeq: 5, oldestSeq: 1, truncated: false, transitions: [] });
      if (url.endsWith('/api/v1/host/autosave'))
        return jsonResp({ available: false, corrupt: false, storageDegraded: false, usingFallbackDir: true });

      if (url.endsWith('/api/v1/host/network') && method === 'GET') {
        return jsonResp(networkState);
      }
      if (url.endsWith('/api/v1/host/network/select') && method === 'POST') {
        const body = JSON.parse(String(init?.body)) as { ip?: string; auto?: boolean };
        networkState = makeNetworkResponse({
          activeIp: body.ip ?? '10.0.0.15',
          playUrl: `http://${body.ip ?? '10.0.0.15'}:8080/play`,
          manualOverride: !body.auto,
        });
        return jsonResp(networkState);
      }
      if (url.endsWith('/api/v1/host/network/refresh') && method === 'POST') {
        networkState = makeNetworkResponse({
          activeIp: '',
          playUrl: 'http://localhost:8080/play',
          lanUrls: [],
          offline: true,
          ipLost: true,
          ipLostWarning: 'O IP de rede local (10.0.0.15) foi perdido. A Sala continua operando em modo offline.',
          candidates: [],
        });
        return jsonResp(networkState);
      }
      if (url.endsWith('/api/v1/host/save/export') && method === 'GET') {
        exportCalled = true;
        return new Response('{"schemaVersion":1}', {
          status: 200,
          headers: {
            'Content-Type': 'application/json',
            'Content-Disposition': 'attachment; filename="cockpit-interlagos-f1-20260101-1200.save.json"',
          },
        });
      }
      if (url.endsWith('/api/v1/host/shutdown') && method === 'POST') {
        shutdownCalled = true;
        return jsonResp({ shuttingDown: true, message: 'O Anfitrião encerrou o Cockpit Digital.' }, 202);
      }
      return jsonResp({ error: { code: 'NOT_FOUND', message: 'Not found' } }, 404);
    });

    const client = new CockpitClient({ fetchImpl });
    render(
      <HostApp
        client={client}
        wsUrl="ws://localhost:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    // Effective fallback data directory & VPN warning are displayed.
    expect(await screen.findByText(/VPN ativa detectada/i)).toBeInTheDocument();
    expect(screen.getByText(/AppData\\Roaming\\cockpit-digital/i)).toBeInTheDocument();

    // Collapsible connection help block ("Celulares não conseguem conectar?").
    const helpBtn = screen.getByRole('button', { name: /Celulares não conseguem conectar\?/i });
    expect(helpBtn).toHaveAttribute('aria-expanded', 'false');
    fireEvent.click(helpBtn);
    expect(helpBtn).toHaveAttribute('aria-expanded', 'true');
    expect(screen.getByText(/nunca altera regras de firewall/i)).toBeInTheDocument();

    // Manual IP selector switches to Ethernet 10.0.0.15.
    const ipSelect = screen.getByLabelText(/Selecionar IP da LAN/i);
    fireEvent.change(ipSelect, { target: { value: '10.0.0.15' } });
    expect(await screen.findByText('http://10.0.0.15:8080/play')).toBeInTheDocument();

    // Clicking "Atualizar IPs" transitions to offline + lost-IP warning + local /play shortcut.
    fireEvent.click(screen.getByRole('button', { name: /Atualizar IPs/i }));
    expect(await screen.findByText(/foi perdido/i)).toBeInTheDocument();
    expect(screen.getByRole('link', { name: /Testar Painel de Controle localmente/i })).toHaveAttribute(
      'href',
      'http://localhost:8080/play',
    );

    // Clicking "Encerrar aplicativo" during an active race displays reinforced confirmation with auto-save reminder and export shortcut.
    fireEvent.click(screen.getByRole('button', { name: /Encerrar aplicativo/i }));
    const dialog = await screen.findByRole('alertdialog');
    expect(dialog).toHaveTextContent(/auto-save/i);

    const exportBtn = screen.getByRole('button', { name: /Exportar Arquivo de Partida antes de encerrar/i });
    fireEvent.click(exportBtn);
    await waitFor(() => expect(exportCalled).toBe(true));

    fireEvent.click(screen.getByRole('button', { name: /Confirmar Encerramento do Aplicativo/i }));
    await waitFor(() => expect(shutdownCalled).toBe(true));
    expect(await screen.findByText(/O Anfitrião encerrou o Cockpit Digital/i)).toBeInTheDocument();
  });

  it('BoardApp (/): updates QR code & LAN URL in real time on network_changed without restarting Sala, and shows shutdown notice without reconnect loop', async () => {
    const lobby = makeLobbyRoom();
    const fetchImpl: typeof fetch = vi.fn(async (input) => {
      const url = String(input);
      if (url.endsWith('/api/v1/info')) return jsonResp(makeInfo({ isLoopback: false }));
      if (url.endsWith('/api/v1/room')) return jsonResp(lobby);
      if (url.endsWith('/api/v1/track')) return jsonResp({ trackHash: lobby.trackHash, track: interlagosTrack });
      return jsonResp({ error: { code: 'NOT_FOUND', message: 'Not found' } }, 404);
    });

    const client = new CockpitClient({ fetchImpl });
    render(
      <BoardApp
        client={client}
        wsUrl="ws://192.168.1.50:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    expect(await screen.findByText('http://192.168.1.50:8080/play')).toBeInTheDocument();
    const ws = MockWS.instances[0];
    act(() => {
      ws.open();
      ws.receive({ type: 'snapshot', room: lobby });
    });

    // Server broadcasts network_changed when Host picks another IP.
    act(() => {
      ws.receive({
        type: 'network_changed',
        activeIp: '10.0.0.15',
        playUrl: 'http://10.0.0.15:8080/play',
        lanUrls: ['http://10.0.0.15:8080'],
        offline: false,
      });
    });

    expect(await screen.findByText('http://10.0.0.15:8080/play')).toBeInTheDocument();

    // Server broadcasts shutdown + close 1001 Going Away -> friendly notice, NO reconnect loop!
    vi.useFakeTimers();
    const initialWsCount = MockWS.instances.length;
    act(() => {
      ws.receive({ type: 'shutdown', message: 'O Anfitrião encerrou o Cockpit Digital.' });
      ws.close(1001);
    });
    act(() => {
      vi.advanceTimersByTime(10000);
    });
    expect(MockWS.instances.length).toBe(initialWsCount);
    expect(screen.getByText(/O Anfitrião encerrou o Cockpit Digital/i)).toBeInTheDocument();
  });

  it('ControllerApp (/play): shows friendly shutdown notice and stops reconnecting after shutdown + 1001', async () => {
    const lobby = makeLobbyRoom();
    const fetchImpl: typeof fetch = vi.fn(async (input) => {
      const url = String(input);
      if (url.endsWith('/api/v1/room')) return jsonResp(lobby);
      return jsonResp({ error: { code: 'NOT_FOUND', message: 'Not found' } }, 404);
    });

    const client = new CockpitClient({ fetchImpl });
    render(
      <ControllerApp
        client={client}
        wsUrl="ws://192.168.1.50:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    await screen.findByRole('button', { name: /Entrar na Sala/i });
    const ws = MockWS.instances[0];
    act(() => {
      ws.open();
      ws.receive({ type: 'snapshot', room: lobby });
    });

    vi.useFakeTimers();
    const initialCount = MockWS.instances.length;
    act(() => {
      ws.receive({ type: 'shutdown', message: 'O Anfitrião encerrou o Cockpit Digital.' });
      ws.close(1001);
    });
    act(() => {
      vi.advanceTimersByTime(10000);
    });

    expect(MockWS.instances.length).toBe(initialCount);
    expect(screen.getByText(/O Anfitrião encerrou o Cockpit Digital/i)).toBeInTheDocument();
    expect(screen.getByText('Encerrado')).toBeInTheDocument();
  });
});

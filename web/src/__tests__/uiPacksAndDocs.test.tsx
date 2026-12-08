import { readdirSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { BoardApp } from '../board/BoardApp';
import { ControllerApp } from '../controller/ControllerApp';
import { HostApp } from '../host/HostApp';
import { CockpitClient, saveSession } from '../shared/client';
import type {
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

function makeActiveRaceRoom(): RoomSnapshot {
  return {
    protocolVersion: 1,
    seq: 7,
    phase: 'racing',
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
    ],
    race: {
      phase: 'racing',
      subphase: '',
      round: 1,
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
          name: 'Ayrton',
          color: 'yellow',
          gridPosition: 1,
          position: 1,
          q: 5,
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
      ],
    },
  };
}

describe('Pacotes locais de interface (uis/), ui_changed e links discretos', () => {
  beforeEach(() => {
    MockWS.instances = [];
    localStorage.clear();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('lets /host list UI packs with PT-BR diagnostics and switch board/controller slots dynamically during a race', async () => {
    const selectPayloads: string[] = [];
    const fetchImpl = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      const method = init?.method ?? 'GET';
      if (url.endsWith('/api/v1/info')) {
        return new Response(JSON.stringify(makeInfo(true)), { status: 200 });
      }
      if (url.endsWith('/api/v1/host/status')) {
        return new Response(JSON.stringify({ canUndo: false, undoDepth: 0 }), { status: 200 });
      }
      if (url.endsWith('/api/v1/host/tracks')) {
        return new Response(JSON.stringify({ activeTrackId: 'interlagos-f1', tracks: [], invalidTracks: [] }), { status: 200 });
      }
      if (url.includes('/api/v1/events')) {
        return new Response(JSON.stringify({ currentSeq: 7, oldestSeq: 1, truncated: false, transitions: [] }), { status: 200 });
      }
      if (url.endsWith('/api/v1/host/uis') && method === 'GET') {
        return new Response(
          JSON.stringify({
            slots: { board: 'official', controller: 'official' },
            packs: [
              {
                id: 'retro-board',
                slug: 'retro-board',
                name: 'Mesa Retrô TV',
                version: '1.0.0',
                protocolVersion: 1,
                hasBoard: true,
                hasController: false,
                source: 'directory',
              },
              {
                id: 'compact-pad',
                slug: 'compact-pad',
                name: 'Painel Compacto',
                version: '1.2.0',
                protocolVersion: 1,
                hasBoard: false,
                hasController: true,
                source: 'directory',
              },
            ],
            invalidPacks: [
              {
                slug: 'broken-theme',
                fileName: 'uis/broken-theme/ui.json',
                errors: [{ code: 'INVALID_SCHEMA', message: 'Manifesto inválido em broken-theme.' }],
              },
            ],
          }),
          { status: 200 },
        );
      }
      if (url.endsWith('/api/v1/host/uis/select') && method === 'POST') {
        const bodyStr = String(init?.body ?? '{}');
        selectPayloads.push(bodyStr);
        const parsed = JSON.parse(bodyStr) as { board?: string; controller?: string };
        return new Response(
          JSON.stringify({
            slots: {
              board: parsed.board ?? 'retro-board',
              controller: parsed.controller ?? 'official',
            },
          }),
          { status: 200 },
        );
      }
      return new Response(JSON.stringify(makeActiveRaceRoom()), { status: 200 });
    });

    render(
      <HostApp
        client={new CockpitClient({ fetchImpl: fetchImpl as unknown as typeof fetch })}
        wsUrl="ws://localhost:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      />,
    );

    const boardSelect = await screen.findByLabelText(/Interface do Tabuleiro/i);
    const ctrlSelect = await screen.findByLabelText(/Interface do Painel de Controle/i);

    // Invalid pack diagnostics displayed in PT-BR
    expect(await screen.findByText(/uis\/broken-theme\/ui\.json/i)).toBeInTheDocument();
    expect(screen.getByText(/Manifesto inválido em broken-theme/i)).toBeInTheDocument();

    // Switch board slot dynamically during an active race
    fireEvent.change(boardSelect, { target: { value: 'retro-board' } });
    await waitFor(() =>
      expect(selectPayloads.some((p) => p.includes('"board":"retro-board"'))).toBe(true),
    );

    // Switch controller slot independently
    fireEvent.change(ctrlSelect, { target: { value: 'compact-pad' } });
    await waitFor(() =>
      expect(selectPayloads.some((p) => p.includes('"controller":"compact-pad"'))).toBe(true),
    );
  });

  it('reloads BoardApp only when board slot changes via ui_changed and exposes docs links in host ribbon', async () => {
    const onUiReload = vi.fn();
    const fetchImpl = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.endsWith('/api/v1/info')) return new Response(JSON.stringify(makeInfo(true)), { status: 200 });
      if (url.endsWith('/api/v1/track')) {
        return new Response(JSON.stringify({ trackHash: 'a'.repeat(64), track: interlagosTrack }), { status: 200 });
      }
      if (url.endsWith('/api/v1/host/status')) return new Response(JSON.stringify({ canUndo: false, undoDepth: 0 }), { status: 200 });
      if (url.endsWith('/api/v1/host/tracks')) {
        return new Response(JSON.stringify({ activeTrackId: 'interlagos-f1', tracks: [], invalidTracks: [] }), { status: 200 });
      }
      return new Response(JSON.stringify(makeActiveRaceRoom()), { status: 200 });
    });

    render(
      <BoardApp
        client={new CockpitClient({ fetchImpl: fetchImpl as unknown as typeof fetch })}
        wsUrl="ws://localhost:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
        onUiReload={onUiReload}
      />,
    );

    const toggleBtn = await screen.findByRole('button', { name: /Anfitrião/i });
    fireEvent.click(toggleBtn);
    const ribbon = await screen.findByLabelText(/Controles do Anfitrião/i);

    expect(within(ribbon).getByRole('link', { name: /Regras/i })).toHaveAttribute('href', '/about');
    expect(within(ribbon).getByRole('link', { name: /Guia/i })).toHaveAttribute('href', '/guide');
    expect(within(ribbon).getByRole('link', { name: /Criar/i })).toHaveAttribute('href', '/create');

    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[MockWS.instances.length - 1];
    act(() => {
      ws.open();
      // Only controller changed -> Board must NOT reload
      ws.receive({ type: 'ui_changed', slots: { board: 'official', controller: 'compact-pad' } });
    });
    expect(onUiReload).not.toHaveBeenCalled();

    act(() => {
      // Board changed -> Board MUST reload
      ws.receive({ type: 'ui_changed', slots: { board: 'retro-board', controller: 'compact-pad' } });
    });
    expect(onUiReload).toHaveBeenCalledTimes(1);
  });

  it('reloads ControllerApp only when controller slot changes via ui_changed and provides Help menu in header', async () => {
    saveSession({ pilotId: 'pilot-1', token: 'tok-1234567890abcdef' });
    const onUiReload = vi.fn();
    const fetchImpl = vi.fn(async () => {
      return new Response(JSON.stringify(makeActiveRaceRoom()), { status: 200 });
    });

    render(
      <ControllerApp
        client={new CockpitClient({ fetchImpl: fetchImpl as unknown as typeof fetch })}
        wsUrl="ws://192.168.1.25:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
        onUiReload={onUiReload}
      />,
    );

    // Compact help button visible in header during active race
    const helpBtn = await screen.findByRole('button', { name: /Ajuda/i });
    fireEvent.click(helpBtn);
    expect(await screen.findByRole('link', { name: /Regras F-1/i })).toHaveAttribute('href', '/about');
    expect(screen.getByRole('link', { name: /Guia da Sala/i })).toHaveAttribute('href', '/guide');
    expect(screen.getByRole('link', { name: /Criar Pistas/i })).toHaveAttribute('href', '/create');

    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[MockWS.instances.length - 1];
    act(() => {
      ws.open();
      // Only board changed -> Controller must NOT reload
      ws.receive({ type: 'ui_changed', slots: { board: 'retro-board', controller: 'official' } });
    });
    expect(onUiReload).not.toHaveBeenCalled();

    act(() => {
      // Controller changed -> Controller MUST reload
      ws.receive({ type: 'ui_changed', slots: { board: 'retro-board', controller: 'compact-pad' } });
    });
    expect(onUiReload).toHaveBeenCalledTimes(1);
  });

  it('keeps /play controller bundle isolated from board/ SVG renderer and /host console', () => {
    const controllerDir = resolve(repoRoot, 'web', 'src', 'controller');
    const files = readdirSync(controllerDir).filter((f) => f.endsWith('.ts') || f.endsWith('.tsx'));
    expect(files.length).toBeGreaterThan(0);
    for (const file of files) {
      const src = readFileSync(resolve(controllerDir, file), 'utf8');
      expect(src, `${file} must not import board/`).not.toMatch(/from\s+['"]\.\.\/board\//);
      expect(src, `${file} must not import host/`).not.toMatch(/from\s+['"]\.\.\/host\//);
    }
  });
});

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  ApiError,
  CockpitClient,
  CockpitSocket,
  clearSavedSession,
  loadSavedSession,
  saveSession,
} from '../shared/client';
import type { RoomSnapshot, WsServerFrame } from '../shared/protocol';

class FakeWebSocket {
  static instances: FakeWebSocket[] = [];
  readonly url: string;
  readyState = 0; // CONNECTING
  sent: string[] = [];
  onopen: (() => void) | null = null;
  onmessage: ((ev: { data: string }) => void) | null = null;
  onclose: ((ev: { code: number }) => void) | null = null;
  onerror: (() => void) | null = null;

  constructor(url: string) {
    this.url = url;
    FakeWebSocket.instances.push(this);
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

  close(code = 1000) {
    this.readyState = 3;
    this.onclose?.({ code });
  }
}

const sampleRoom: RoomSnapshot = {
  protocolVersion: 1,
  seq: 3,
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
  ],
  race: null,
};

describe('CockpitClient HTTP & session storage', () => {
  beforeEach(() => {
    localStorage.clear();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('persists and clears pilot session in localStorage', () => {
    expect(loadSavedSession()).toBeNull();
    saveSession({ pilotId: 'pilot-1', token: 'tok-1234567890abcdef' });
    expect(loadSavedSession()).toEqual({ pilotId: 'pilot-1', token: 'tok-1234567890abcdef' });
    clearSavedSession();
    expect(loadSavedSession()).toBeNull();
  });

  it('sends Bearer token on profile PATCH and parses PT-BR ApiError envelope', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ id: 'pilot-1', name: 'Senna', color: 'blue', connected: true, seatClaimed: true }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            error: { code: 'COLOR_ALREADY_TAKEN', message: 'A cor escolhida já está ocupada por outro Piloto.' },
          }),
          { status: 409, headers: { 'Content-Type': 'application/json' } },
        ),
      );

    const client = new CockpitClient({ fetchImpl: fetchMock as unknown as typeof fetch });
    const updated = await client.updatePilotProfile('my-token', { name: 'Senna', color: 'blue' });
    expect(updated.name).toBe('Senna');
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/pilot/profile',
      expect.objectContaining({
        method: 'PATCH',
        headers: expect.objectContaining({ Authorization: 'Bearer my-token' }),
      }),
    );

    await expect(client.joinSession({ name: 'Alain', color: 'blue' })).rejects.toMatchObject({
      name: 'ApiError',
      status: 409,
      code: 'COLOR_ALREADY_TAKEN',
      message: 'A cor escolhida já está ocupada por outro Piloto.',
    } satisfies Partial<ApiError>);
  });

  it('calls host control, events, and one-time transfer endpoints cleanly', async () => {
    const calls: Array<{ url: string; method?: string; body?: string }> = [];
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      calls.push({ url: String(input), method: init?.method, body: init?.body as string | undefined });
      return new Response(JSON.stringify({ ok: true }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      });
    });

    const client = new CockpitClient({ fetchImpl: fetchMock as unknown as typeof fetch });
    await client.fetchEvents(12);
    await client.fetchHostStatus();
    await client.pauseHostRace();
    await client.resumeHostRace();
    await client.undoHostAction();
    await client.createHostPilotTransfer('pilot-1');
    await client.claimTransfer('0123456789abcdef0123456789abcdef');
    await client.abandonHostPilot('pilot-2');
    await client.finishHostRaceEarly();
    await client.cancelHostRace();
    await client.newHostRaceSameGroup();
    await client.resetHostRoom();

    expect(calls.map((c) => `${c.method ?? 'GET'} ${c.url}`)).toEqual([
      'GET /api/v1/events?sinceSeq=12',
      'GET /api/v1/host/status',
      'POST /api/v1/host/pause',
      'POST /api/v1/host/resume',
      'POST /api/v1/host/undo',
      'POST /api/v1/host/pilots/pilot-1/transfer',
      'POST /api/v1/session/transfer',
      'POST /api/v1/host/pilots/pilot-2/abandon',
      'POST /api/v1/host/finish-early',
      'POST /api/v1/host/cancel',
      'POST /api/v1/host/new-race',
      'POST /api/v1/host/reset',
    ]);
  });
});

describe('CockpitSocket post-connect auth and automatic reconnection', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    FakeWebSocket.instances = [];
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it('never puts token in query string, authenticates post-connect, and auto-reconnects after drop', () => {
    const frames: WsServerFrame[] = [];
    const socket = new CockpitSocket({
      url: 'ws://192.168.1.10:8080/ws/v1',
      auth: { type: 'pilot', token: 'secret-token-value' },
      webSocketFactory: (url) => new FakeWebSocket(url) as unknown as WebSocket,
      onFrame: (f) => frames.push(f),
    });

    socket.connect();
    expect(FakeWebSocket.instances).toHaveLength(1);
    const ws1 = FakeWebSocket.instances[0];
    expect(ws1.url).toBe('ws://192.168.1.10:8080/ws/v1');
    expect(ws1.url).not.toContain('token=');

    ws1.open();
    expect(ws1.sent).toEqual([JSON.stringify({ type: 'auth', token: 'secret-token-value' })]);

    ws1.receive({ type: 'snapshot', room: sampleRoom });
    expect(frames).toHaveLength(1);

    // Simulate network drop -> auto reconnect after backoff and re-send auth frame
    ws1.close(1006);
    vi.advanceTimersByTime(1500);
    expect(FakeWebSocket.instances).toHaveLength(2);
    const ws2 = FakeWebSocket.instances[1];
    ws2.open();
    expect(ws2.sent).toEqual([JSON.stringify({ type: 'auth', token: 'secret-token-value' })]);

    socket.disconnect();
  });
});

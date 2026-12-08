import type {
  AutosaveStatus,
  ErrorEnvelope,
  EventsResponse,
  HostExtras,
  HostNetworkResponse,
  HostNetworkSelectRequest,
  HostSaveLoadResponse,
  HostSettingsPatch,
  HostShutdownResponse,
  HostTracksResponse,
  HostTrackUploadResponse,
  HostTransferResponse,
  HostUiSelectRequest,
  HostUiSelectResponse,
  HostUisResponse,
  PilotActionPayload,
  PilotActionResponse,
  PilotProfileRequest,
  PilotSummary,
  RoomSettings,
  RoomSnapshot,
  ServerInfo,
  SessionJoinRequest,
  SessionJoinResponse,
  TrackResponse,
  TrackValidateResponse,
  WsClientFrame,
  WsServerFrame,
} from './protocol';

const SESSION_STORAGE_KEY = 'cockpit.pilotSession.v1';

export interface SavedPilotSession {
  pilotId: string;
  token: string;
}

export function loadSavedSession(): SavedPilotSession | null {
  try {
    const raw = localStorage.getItem(SESSION_STORAGE_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<SavedPilotSession>;
    if (typeof parsed.pilotId === 'string' && typeof parsed.token === 'string' && parsed.token.length > 0) {
      return { pilotId: parsed.pilotId, token: parsed.token };
    }
    return null;
  } catch {
    return null;
  }
}

export function saveSession(session: SavedPilotSession): void {
  try {
    localStorage.setItem(SESSION_STORAGE_KEY, JSON.stringify(session));
  } catch {
    // Ignore storage quota / private mode errors cleanly.
  }
}

export function clearSavedSession(): void {
  try {
    localStorage.removeItem(SESSION_STORAGE_KEY);
  } catch {
    // Ignore storage errors cleanly.
  }
}

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly details?: unknown;

  constructor(status: number, code: string, message: string, details?: unknown) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.details = details;
  }
}

export interface CockpitClientOptions {
  baseUrl?: string;
  fetchImpl?: typeof fetch;
}

export class CockpitClient {
  private readonly baseUrl: string;
  private readonly fetchImpl: typeof fetch;

  constructor(options: CockpitClientOptions = {}) {
    this.baseUrl = (options.baseUrl ?? '').replace(/\/$/, '');
    this.fetchImpl = options.fetchImpl ?? ((...args) => fetch(...args));
  }

  private async request<T>(
    path: string,
    init: RequestInit = {},
    token?: string,
  ): Promise<T> {
    const headers: Record<string, string> = {};
    if (init.body !== undefined) {
      headers['Content-Type'] = 'application/json';
    }
    if (token) {
      headers['Authorization'] = `Bearer ${token}`;
    }

    const resp = await this.fetchImpl(`${this.baseUrl}${path}`, {
      ...init,
      headers: {
        ...headers,
        ...(init.headers as Record<string, string> | undefined),
      },
    });

    if (resp.status === 204) {
      return undefined as T;
    }

    const text = await resp.text();
    let parsed: unknown = null;
    if (text.length > 0) {
      try {
        parsed = JSON.parse(text);
      } catch {
        parsed = null;
      }
    }

    if (!resp.ok) {
      const env = parsed as Partial<ErrorEnvelope> | null;
      if (env?.error?.code && env.error.message) {
        throw new ApiError(resp.status, env.error.code, env.error.message, env.error.details);
      }
      throw new ApiError(
        resp.status,
        'HTTP_ERROR',
        `Falha na comunicação com o servidor (HTTP ${resp.status}).`,
      );
    }

    return parsed as T;
  }

  fetchInfo(): Promise<ServerInfo> {
    return this.request<ServerInfo>('/api/v1/info');
  }

  fetchRoom(): Promise<RoomSnapshot> {
    return this.request<RoomSnapshot>('/api/v1/room');
  }

  fetchTrack(): Promise<TrackResponse> {
    return this.request<TrackResponse>('/api/v1/track');
  }

  fetchTrackById(trackId: string): Promise<TrackResponse> {
    return this.request<TrackResponse>(`/api/v1/tracks/${encodeURIComponent(trackId)}`);
  }

  validateTrackDraft(rawJson: string): Promise<TrackValidateResponse> {
    return this.request<TrackValidateResponse>('/api/v1/tracks/validate', {
      method: 'POST',
      body: rawJson,
    });
  }

  fetchEvents(sinceSeq = 0): Promise<EventsResponse> {
    return this.request<EventsResponse>(`/api/v1/events?sinceSeq=${encodeURIComponent(String(sinceSeq))}`);
  }

  joinSession(req: SessionJoinRequest): Promise<SessionJoinResponse> {
    return this.request<SessionJoinResponse>('/api/v1/session/join', {
      method: 'POST',
      body: JSON.stringify(req),
    });
  }

  claimSeat(pilotId: string): Promise<SessionJoinResponse> {
    return this.request<SessionJoinResponse>('/api/v1/session/claim', {
      method: 'POST',
      body: JSON.stringify({ pilotId }),
    });
  }

  claimTransfer(transferToken: string): Promise<SessionJoinResponse> {
    return this.request<SessionJoinResponse>('/api/v1/session/transfer', {
      method: 'POST',
      body: JSON.stringify({ transferToken }),
    });
  }

  updatePilotProfile(token: string, patch: PilotProfileRequest): Promise<PilotSummary> {
    return this.request<PilotSummary>(
      '/api/v1/pilot/profile',
      {
        method: 'PATCH',
        body: JSON.stringify(patch),
      },
      token,
    );
  }

  deleteSession(token: string): Promise<void> {
    return this.request<void>('/api/v1/session', { method: 'DELETE' }, token);
  }

  updateHostSettings(patch: HostSettingsPatch): Promise<RoomSettings> {
    return this.request<RoomSettings>('/api/v1/host/settings', {
      method: 'PATCH',
      body: JSON.stringify(patch),
    });
  }

  removeHostPilot(pilotId: string): Promise<void> {
    return this.request<void>(`/api/v1/host/pilots/${encodeURIComponent(pilotId)}`, {
      method: 'DELETE',
    });
  }

  fetchHostTracks(): Promise<HostTracksResponse> {
    return this.request<HostTracksResponse>('/api/v1/host/tracks');
  }

  selectHostTrack(trackId: string): Promise<RoomSnapshot> {
    return this.request<RoomSnapshot>('/api/v1/host/tracks/select', {
      method: 'POST',
      body: JSON.stringify({ trackId }),
    });
  }

  uploadHostTrack(rawJson: string): Promise<HostTrackUploadResponse> {
    return this.request<HostTrackUploadResponse>('/api/v1/host/tracks/upload', {
      method: 'POST',
      body: rawJson,
    });
  }

  fetchHostUis(): Promise<HostUisResponse> {
    return this.request<HostUisResponse>('/api/v1/host/uis');
  }

  selectHostUis(req: HostUiSelectRequest): Promise<HostUiSelectResponse> {
    return this.request<HostUiSelectResponse>('/api/v1/host/uis/select', {
      method: 'POST',
      body: JSON.stringify(req),
    });
  }

  fetchHostNetwork(): Promise<HostNetworkResponse> {
    return this.request<HostNetworkResponse>('/api/v1/host/network');
  }

  refreshHostNetwork(): Promise<HostNetworkResponse> {
    return this.request<HostNetworkResponse>('/api/v1/host/network/refresh', {
      method: 'POST',
    });
  }

  selectHostNetwork(req: HostNetworkSelectRequest): Promise<HostNetworkResponse> {
    return this.request<HostNetworkResponse>('/api/v1/host/network/select', {
      method: 'POST',
      body: JSON.stringify(req),
    });
  }

  shutdownHostApp(): Promise<HostShutdownResponse> {
    return this.request<HostShutdownResponse>('/api/v1/host/shutdown', {
      method: 'POST',
    });
  }

  startHostRace(): Promise<RoomSnapshot> {
    return this.request<RoomSnapshot>('/api/v1/host/start', {
      method: 'POST',
    });
  }

  fetchHostStatus(): Promise<HostExtras> {
    return this.request<HostExtras>('/api/v1/host/status');
  }

  pauseHostRace(): Promise<RoomSnapshot> {
    return this.request<RoomSnapshot>('/api/v1/host/pause', {
      method: 'POST',
    });
  }

  resumeHostRace(force = false): Promise<RoomSnapshot> {
    return this.request<RoomSnapshot>('/api/v1/host/resume', {
      method: 'POST',
      ...(force ? { body: JSON.stringify({ force: true }) } : {}),
    });
  }

  async exportHostSave(): Promise<{ blob: Blob; filename: string }> {
    const resp = await this.fetchImpl(`${this.baseUrl}/api/v1/host/save/export`, {
      method: 'GET',
    });
    if (!resp.ok) {
      const text = await resp.text();
      let parsed: Partial<ErrorEnvelope> | null = null;
      try {
        parsed = JSON.parse(text) as Partial<ErrorEnvelope>;
      } catch {
        parsed = null;
      }
      if (parsed?.error?.code && parsed.error.message) {
        throw new ApiError(resp.status, parsed.error.code, parsed.error.message, parsed.error.details);
      }
      throw new ApiError(
        resp.status,
        'HTTP_ERROR',
        `Não foi possível exportar o Arquivo de Partida (HTTP ${resp.status}).`,
      );
    }
    const cd = resp.headers.get('Content-Disposition') ?? '';
    const match = /filename="([^"]+)"/i.exec(cd);
    const filename = match?.[1] ?? 'cockpit-partida.save.json';
    const text = await resp.text();
    const blob = new Blob([text], { type: 'application/json; charset=utf-8' });
    return { blob, filename };
  }

  loadHostSave(rawJson: string): Promise<HostSaveLoadResponse> {
    return this.request<HostSaveLoadResponse>('/api/v1/host/save/load', {
      method: 'POST',
      body: rawJson,
    });
  }

  fetchHostAutosave(): Promise<AutosaveStatus> {
    return this.request<AutosaveStatus>('/api/v1/host/autosave');
  }

  resumeHostAutosave(): Promise<HostSaveLoadResponse> {
    return this.request<HostSaveLoadResponse>('/api/v1/host/autosave/resume', {
      method: 'POST',
    });
  }

  discardHostAutosave(): Promise<AutosaveStatus> {
    return this.request<AutosaveStatus>('/api/v1/host/autosave', {
      method: 'DELETE',
    });
  }

  undoHostAction(): Promise<PilotActionResponse> {
    return this.request<PilotActionResponse>('/api/v1/host/undo', {
      method: 'POST',
    });
  }

  createHostPilotTransfer(pilotId: string): Promise<HostTransferResponse> {
    return this.request<HostTransferResponse>(
      `/api/v1/host/pilots/${encodeURIComponent(pilotId)}/transfer`,
      { method: 'POST' },
    );
  }

  abandonHostPilot(pilotId: string): Promise<PilotActionResponse> {
    return this.request<PilotActionResponse>(
      `/api/v1/host/pilots/${encodeURIComponent(pilotId)}/abandon`,
      { method: 'POST' },
    );
  }

  finishHostRaceEarly(): Promise<PilotActionResponse> {
    return this.request<PilotActionResponse>('/api/v1/host/finish-early', {
      method: 'POST',
    });
  }

  cancelHostRace(): Promise<PilotActionResponse> {
    return this.request<PilotActionResponse>('/api/v1/host/cancel', {
      method: 'POST',
    });
  }

  newHostRaceSameGroup(): Promise<PilotActionResponse> {
    return this.request<PilotActionResponse>('/api/v1/host/new-race', {
      method: 'POST',
    });
  }

  resetHostRoom(): Promise<PilotActionResponse> {
    return this.request<PilotActionResponse>('/api/v1/host/reset', {
      method: 'POST',
    });
  }

  setPilotIntent(token: string, actionId: string | null): Promise<void> {
    return this.request<void>(
      '/api/v1/pilot/intent',
      {
        method: 'PUT',
        body: JSON.stringify({ actionId }),
      },
      token,
    );
  }

  submitPilotAction(
    token: string,
    expectedSeq: number,
    action: PilotActionPayload,
  ): Promise<PilotActionResponse> {
    return this.request<PilotActionResponse>(
      '/api/v1/pilot/action',
      {
        method: 'POST',
        body: JSON.stringify({ expectedSeq, action }),
      },
      token,
    );
  }
}

export type SocketAuthConfig =
  | { type: 'anonymous' }
  | { type: 'pilot'; token: string }
  | { type: 'host' };

export type ConnectionState = 'connecting' | 'connected' | 'reconnecting' | 'disconnected';

export interface CockpitSocketOptions {
  url?: string;
  auth?: SocketAuthConfig;
  webSocketFactory?: (url: string) => WebSocket;
  onFrame: (frame: WsServerFrame) => void;
  onConnectionChange?: (state: ConnectionState) => void;
}

export function defaultWsUrl(): string {
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  return `${proto}//${window.location.host}/ws/v1`;
}

export class CockpitSocket {
  private readonly url: string;
  private readonly webSocketFactory: (url: string) => WebSocket;
  private readonly onFrame: (frame: WsServerFrame) => void;
  private readonly onConnectionChange?: (state: ConnectionState) => void;

  private auth: SocketAuthConfig;
  private ws: WebSocket | null = null;
  private stopped = false;
  private reconnectAttempts = 0;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;

  constructor(options: CockpitSocketOptions) {
    this.url = options.url ?? defaultWsUrl();
    this.auth = options.auth ?? { type: 'anonymous' };
    this.webSocketFactory = options.webSocketFactory ?? ((u) => new WebSocket(u));
    this.onFrame = options.onFrame;
    this.onConnectionChange = options.onConnectionChange;
  }

  connect(): void {
    this.stopped = false;
    this.openSocket();
  }

  setAuth(nextAuth: SocketAuthConfig): void {
    this.auth = nextAuth;
    if (this.ws && this.ws.readyState === 1) {
      this.sendAuthFrame();
    }
  }

  requestResync(sinceSeq: number): void {
    if (this.ws && this.ws.readyState === 1) {
      const frame: WsClientFrame = { type: 'resync', sinceSeq };
      this.ws.send(JSON.stringify(frame));
    }
  }

  disconnect(): void {
    this.stopped = true;
    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
    if (this.ws) {
      const sock = this.ws;
      this.ws = null;
      sock.close(1000, 'client disconnect');
    }
    this.onConnectionChange?.('disconnected');
  }

  private openSocket(): void {
    if (this.stopped) return;
    this.onConnectionChange?.(this.reconnectAttempts > 0 ? 'reconnecting' : 'connecting');

    const sock = this.webSocketFactory(this.url);
    this.ws = sock;

    sock.onopen = () => {
      if (this.ws !== sock) return;
      this.reconnectAttempts = 0;
      this.onConnectionChange?.('connected');
      this.sendAuthFrame();
    };

    sock.onmessage = (ev) => {
      if (this.ws !== sock) return;
      try {
        const frame = JSON.parse(String(ev.data)) as WsServerFrame;
        if (frame.type === 'shutdown') {
          this.stopped = true;
        }
        this.onFrame(frame);
      } catch {
        // Ignore malformed frame safely.
      }
    };

    sock.onclose = () => {
      if (this.ws !== sock) return;
      this.ws = null;
      if (this.stopped) {
        this.onConnectionChange?.('disconnected');
        return;
      }
      this.scheduleReconnect();
    };

    sock.onerror = () => {
      // onclose handles reconnection deterministically.
    };
  }

  private sendAuthFrame(): void {
    if (!this.ws || this.ws.readyState !== 1) return;
    let frame: WsClientFrame | null = null;
    if (this.auth.type === 'pilot' && this.auth.token) {
      frame = { type: 'auth', token: this.auth.token };
    } else if (this.auth.type === 'host') {
      frame = { type: 'auth', role: 'host' };
    }
    if (frame) {
      this.ws.send(JSON.stringify(frame));
    }
  }

  private scheduleReconnect(): void {
    this.onConnectionChange?.('reconnecting');
    const delayMs = Math.min(500 * Math.pow(2, this.reconnectAttempts), 5000);
    this.reconnectAttempts += 1;
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null;
      this.openSocket();
    }, delayMs);
  }
}

export function applyPresenceUpdate(
  room: RoomSnapshot,
  pilotId: string,
  connected: boolean,
): RoomSnapshot {
  return {
    ...room,
    pilots: room.pilots.map((p) => (p.id === pilotId ? { ...p, connected } : p)),
  };
}

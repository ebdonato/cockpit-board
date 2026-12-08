export type CarColor = 'blue' | 'red' | 'yellow' | 'green' | 'orange' | 'white';

export type RoomPhase =
  | 'lobby'
  | 'starting'
  | 'racing'
  | 'paused'
  | 'seat_claim'
  | 'finished';

export type TurnOrderMode = 'fixed' | 'dynamic';
export type FinishRule = 'all_finish' | 'first_crosses';
export type MaxTurnAngleDeg = 60 | 120;

export interface ErrorDetail {
  code: string;
  message: string;
  details?: unknown;
}

export interface ErrorEnvelope {
  error: ErrorDetail;
}

export interface WeatherDeckConfig {
  sun: number;
  rain: number;
}

export interface RoomSettings {
  totalLaps: number;
  weatherDeck: WeatherDeckConfig;
  maxTurnAngleDeg: MaxTurnAngleDeg;
  turnOrder: TurnOrderMode;
  finishRule: FinishRule;
}

export type HostSettingsPatch = Partial<RoomSettings>;

export interface PilotSummary {
  id: string;
  name: string;
  color: CarColor;
  connected: boolean;
  seatClaimed: boolean;
}

export interface PilotView {
  pilotId: string;
  name: string;
  color: CarColor;
  connected: boolean;
}

export interface AvailableAction {
  actionId: string;
  type: string;
  [key: string]: unknown;
}

export interface HostExtras {
  canUndo: boolean;
  undoDepth: number;
}

export interface UiSlots {
  board: string;
  controller: string;
}

export interface ServerInfo {
  app: 'cockpit-digital';
  version: string;
  protocolVersion: 1;
  lanUrls: string[];
  playUrl: string;
  activeIp: string;
  port: number;
  offline: boolean;
  isLoopback: boolean;
  uiSlots: UiSlots;
}

export interface RoomSnapshot {
  protocolVersion: 1;
  seq: number;
  phase: RoomPhase;
  trackId: string;
  trackName: string;
  trackHash: string;
  settings: RoomSettings;
  pilots: PilotSummary[];
  race: Record<string, unknown> | null;
}

export interface HexCoord {
  q: number;
  r: number;
}

export type TrackOrientation = 'flat-top' | 'pointy-top';
export type CellSurface = 'track' | 'pit';

export interface TrackCell {
  q: number;
  r: number;
  surface: CellSurface;
  oil?: boolean;
}

export interface TrackBarrier {
  a: HexCoord;
  b: HexCoord;
}

export interface TrackFinishEdge {
  from: HexCoord;
  to: HexCoord;
}

export interface TrackGridSlot {
  position: number;
  q: number;
  r: number;
  direction: number;
}

export interface TrackWeatherPoint {
  number: number;
  hexes: HexCoord[];
}

export interface TrackVisualPalette {
  background?: string;
  gravel?: string;
  asphalt?: string;
  pit?: string;
}

export interface TrackVisualLabel {
  text: string;
  pos: HexCoord;
}

export interface TrackWeatherPointBadge {
  number: number;
  badgePos: HexCoord;
}

export interface TrackVisual {
  displayRotationDeg?: number;
  palette?: TrackVisualPalette;
  labels?: TrackVisualLabel[];
  weatherPointBadges?: TrackWeatherPointBadge[];
}

export interface TrackDefinition {
  schemaVersion: 1;
  id: string;
  name: string;
  version: string;
  author?: string;
  description?: string;
  orientation: TrackOrientation;
  defaultLaps: number;
  restartCutoffWeatherPoint: number;
  cells: TrackCell[];
  barriers: TrackBarrier[];
  finishEdges: TrackFinishEdge[];
  grid: TrackGridSlot[];
  weatherPoints: TrackWeatherPoint[];
  visual?: TrackVisual;
}

export interface TrackValidationError {
  code: string;
  message: string;
  coord?: HexCoord;
  element?: string;
}

export interface TrackSummary {
  id: string;
  name: string;
  version: string;
  author?: string;
  description?: string;
  orientation: TrackOrientation;
  defaultLaps: number;
  cellCount: number;
  pitCount: number;
  oilCount: number;
  hash: string;
  source: 'embedded' | 'directory' | 'upload';
  fileName?: string;
}

export interface InvalidTrackDiagnostic {
  fileName: string;
  errors: TrackValidationError[];
}

export interface HostTracksResponse {
  activeTrackId: string;
  tracks: TrackSummary[];
  invalidTracks: InvalidTrackDiagnostic[];
}

export interface HostTrackUploadResponse {
  track: TrackSummary;
  room: RoomSnapshot;
}

export interface TrackResponse {
  trackHash: string;
  track: TrackDefinition;
}

export interface SessionJoinRequest {
  name: string;
  color: CarColor;
}

export interface SessionJoinResponse {
  pilotId: string;
  token: string;
  pilot: PilotSummary;
}

export interface PilotProfileRequest {
  name?: string;
  color?: CarColor;
}

export type GameEvent =
  | { type: 'pilot_joined'; pilotId: string; name: string; color: CarColor }
  | { type: 'pilot_updated'; pilotId: string; name: string; color: CarColor }
  | { type: 'pilot_left'; pilotId: string }
  | { type: 'pilot_removed'; pilotId: string }
  | { type: 'settings_updated'; settings: RoomSettings }
  | { type: 'track_selected'; trackId: string; trackName: string; trackHash: string };

export type WsClientFrame =
  | { type: 'auth'; token: string }
  | { type: 'auth'; role: 'host' }
  | { type: 'ping' };

export type WsServerFrame =
  | {
      type: 'snapshot';
      room: RoomSnapshot;
      self?: PilotView | null;
      availableActions?: AvailableAction[];
      host?: HostExtras;
    }
  | {
      type: 'state_update';
      seq: number;
      room: RoomSnapshot;
      events: GameEvent[];
      self?: PilotView | null;
      availableActions?: AvailableAction[];
      host?: HostExtras;
    }
  | { type: 'presence'; pilotId: string; connected: boolean }
  | { type: 'intent'; pilotId: string; actionId: string | null }
  | { type: 'auth_ok'; role: 'pilot' | 'host'; pilotId?: string }
  | { type: 'error'; error: ErrorDetail }
  | { type: 'pong' }
  | { type: 'ui_changed'; slots: UiSlots }
  | { type: 'shutdown'; message: string };

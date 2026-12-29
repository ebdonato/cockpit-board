export type CarColor =
  | 'red'
  | 'blue'
  | 'yellow'
  | 'orange'
  | 'black'
  | 'white'
  | 'purple'
  | 'pink'
  | 'brown'
  | 'green'
  | 'gray';

export type RoomPhase =
  | 'lobby'
  | 'starting'
  | 'racing'
  | 'paused'
  | 'seat_claim'
  | 'finished';

export type RacePhase = 'starting' | 'racing' | 'paused' | 'finished';
export type RaceSubphase = '' | 'tire_selection' | 'start_rolls';

export type TurnOrderMode = 'fixed' | 'dynamic';
export type FinishRule = 'all_finish' | 'first_crosses';
export type MaxTurnAngleDeg = 60 | 120;

export type WeatherType = '' | 'sun' | 'rain';
export type TireType = '' | 'slick' | 'rain';
export type CarStatus =
  | 'grid'
  | 'racing'
  | 'oil_spin'
  | 'gravel'
  | 'pit'
  | 'pit_stopped'
  | 'finished'
  | 'abandoned';

export type MoveOutcome = 'track' | 'boxes' | 'oil' | 'gravel' | 'collision' | 'finish';
export type RepairTrack = 'suspension' | 'tires' | 'spoiler' | 'brakes';
export type RepairKind = 'fast' | 'slow';
export type PitActionKind =
  | 'entered_pit_stop'
  | 'pit_repair'
  | 'pit_change_tire'
  | 'pit_request_release';

export type ActionType =
  | 'choose_tire'
  | 'roll_launch'
  | 'move'
  | 'oil_straighten'
  | 'gravel_return'
  | 'pit_repair'
  | 'pit_change_tire'
  | 'pit_request_release'
  | 'stay_stopped';

export interface ErrorDetail {
  code: string;
  message: string;
  details?: unknown;
}

export interface ErrorEnvelope {
  error: ErrorDetail;
}

export interface HexCoord {
  q: number;
  r: number;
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

export type HostSettingsPatch = Partial<RoomSettings> & {
  expectedSeq?: number;
};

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

export interface WearTracks {
  suspension: number;
  tires: number;
  spoiler: number;
  brakes: number;
}

export interface WearDelta {
  suspension?: number;
  tires?: number;
  spoiler?: number;
  brakes?: number;
}

export interface Standing {
  position: number;
  pilotId: string;
  name: string;
  color: CarColor;
  gridPosition: number;
  lap: number;
  status: CarStatus;
  finishOrder?: number;
  abandonOrder?: number;
}

export interface WeatherView {
  sunCount: number;
  rainCount: number;
  sunPct: number;
  rainPct: number;
  currentWeather: WeatherType;
  activeWeatherPoint: number;
  triggerLap: number;
}

export interface CarView {
  pilotId: string;
  name: string;
  color: CarColor;
  gridPosition: number;
  position: number;
  q: number;
  r: number;
  direction: number;
  gear: number;
  vl: number;
  limiterGear: number | null;
  tireMismatch: boolean;
  status: CarStatus;
  tireType: TireType;
  wear: WearTracks;
  reserveCar: boolean;
  lap: number;
  started: boolean;
  progress: number;
  lastLaunchRoll?: [number, number] | number[];
  gravelExitHex?: HexCoord;
  gravelHex?: HexCoord;
  gravelDir?: number;
  finishOrder?: number;
  abandonOrder?: number;
}

export interface RaceView {
  phase: RacePhase;
  subphase: RaceSubphase;
  round: number;
  turnOrder: string[];
  activeIndex: number;
  activePilotId: string;
  leaderLap: number;
  restartCount: number;
  restartWindowOpen: boolean;
  weather: WeatherView;
  cars: CarView[];
  standings: Standing[];
  finishReason?: string;
}

export interface AvailableAction {
  actionId: string;
  type: ActionType;
  tireType?: TireType;
  repairTrack?: RepairTrack;
  repairKind?: RepairKind;
  repairTargetValue?: number;
  pitExitBlocked?: boolean;
  gear?: number;
  useBrake?: boolean;
  direction?: number;
  relativeAngleDeg?: number;
  steps?: number;
  from?: HexCoord;
  path?: HexCoord[];
  destination?: HexCoord;
  outcome?: MoveOutcome;
  crossesFinish?: boolean;
  completesLap?: boolean;
  finishesRace?: boolean;
  triggersWeatherPoint?: boolean;
  weatherPointNumber?: number;
  wearDelta?: WearDelta;
  causesAbandonment?: boolean;
  triggersRestart?: boolean;
  gravelExitTo?: HexCoord;
  collisionTargetPilotId?: string;
}

export interface IntentPreview {
  type: ActionType | string;
  tireType?: TireType;
  repairTrack?: RepairTrack;
  repairKind?: RepairKind;
  gear?: number;
  useBrake?: boolean;
  direction?: number;
  relativeAngleDeg?: number;
  steps?: number;
  from?: HexCoord;
  path?: HexCoord[];
  destination?: HexCoord;
  outcome?: MoveOutcome;
  causesAbandonment?: boolean;
  triggersRestart?: boolean;
  gravelExitTo?: HexCoord;
}

export interface PilotActionPayload {
  type: ActionType;
  actionId?: string;
  tireType?: 'slick' | 'rain';
  repairTrack?: RepairTrack;
  gear?: number;
  direction?: number;
  useBrake?: boolean;
  destination?: HexCoord;
}

export interface PilotActionRequest {
  expectedSeq: number;
  action: PilotActionPayload;
}

export interface PilotActionResponse {
  seq: number;
  room: RoomSnapshot;
  events: GameEvent[];
}

export type SaveIntegrityStatus = 'valid' | 'missing' | 'mismatch';

export interface SaveIntegrityReport {
  status: SaveIntegrityStatus;
  expectedDigest?: string;
  actualDigest: string;
  warning?: string;
}

export interface AutosaveSummary {
  trackId: string;
  trackName: string;
  savedAt: string;
  phase: RacePhase;
  round: number;
  leaderLap: number;
  totalLaps: number;
  pilotCount: number;
  activePilotCount: number;
  integrityStatus: SaveIntegrityStatus;
  integrityWarning?: string;
}

export interface AutosaveStatus {
  available: boolean;
  corrupt: boolean;
  storageDegraded: boolean;
  storageWarning?: string;
  usingFallbackDir: boolean;
  path?: string;
  corruptError?: string;
  summary?: AutosaveSummary;
}

export interface HostSaveLoadResponse {
  room: RoomSnapshot;
  integrity: SaveIntegrityReport;
}

export interface SessionClaimRequest {
  pilotId: string;
}

export interface HostExtras {
  canUndo: boolean;
  undoDepth: number;
  undoBlockedByLaunch?: boolean;
  autosave?: AutosaveStatus;
}

export interface EventTransition {
  seq: number;
  events: GameEvent[];
}

export interface EventsResponse {
  currentSeq: number;
  oldestSeq: number;
  truncated: boolean;
  transitions: EventTransition[];
}

export interface HostTransferResponse {
  pilotId: string;
  pilotName: string;
  pilotColor: CarColor;
  transferToken: string;
  url: string;
}

export interface SessionTransferRequest {
  transferToken: string;
}

export interface UiSlots {
  board: string;
  controller: string;
}

export interface UiPackSummary {
  id: string;
  slug: string;
  name: string;
  version: string;
  protocolVersion: 1;
  author?: string;
  description?: string;
  hasBoard: boolean;
  hasController: boolean;
  source: 'directory';
}

export interface UiValidationError {
  code: string;
  message: string;
  field?: string;
}

export interface InvalidUiPackDiagnostic {
  slug: string;
  fileName: string;
  errors: UiValidationError[];
}

export interface HostUisResponse {
  slots: UiSlots;
  packs: UiPackSummary[];
  invalidPacks: InvalidUiPackDiagnostic[];
}

export interface HostUiSelectRequest {
  board?: string;
  controller?: string;
}

export interface HostUiSelectResponse {
  slots: UiSlots;
}

export type NetworkCandidateKind = 'lan' | 'vpn' | 'virtual';

export interface NetworkCandidate {
  ip: string;
  interfaceName: string;
  kind: NetworkCandidateKind;
  score: number;
  recommended: boolean;
}

export interface HostNetworkResponse {
  activeIp: string;
  playUrl: string;
  localPlayUrl: string;
  lanUrls: string[];
  port: number;
  offline: boolean;
  manualOverride: boolean;
  ipLost: boolean;
  ipLostWarning?: string;
  vpnDetected: boolean;
  vpnInterfaces: string[];
  vpnWarning?: string;
  candidates: NetworkCandidate[];
  dataDir?: string;
  effectiveDataDir?: string;
  usingFallbackDir: boolean;
  storageDegraded: boolean;
  storageWarning?: string;
}

export interface HostNetworkSelectRequest {
  ip?: string;
  auto?: boolean;
}

export interface HostShutdownResponse {
  shuttingDown: true;
  message: string;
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
  race: RaceView | null;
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
  | { type: 'track_selected'; trackId: string; trackName: string; trackHash: string }
  | { type: 'race_started'; gridOrder: string[]; sunCount: number; rainCount: number }
  | { type: 'tire_chosen'; pilotId: string; tireType: 'slick' | 'rain' }
  | {
      type: 'weather_routine';
      weather: 'sun' | 'rain';
      activeWeatherPoint: number;
      triggerLap: number;
      sunCount: number;
      rainCount: number;
      initial?: boolean;
      triggeredByPilotId?: string;
      triggeredWeatherPoint?: number;
    }
  | {
      type: 'pit_action';
      pilotId: string;
      pitAction: PitActionKind;
      repairTrack?: RepairTrack;
      repairKind?: RepairKind;
      wearBefore?: number;
      wearAfter?: number;
      tireType?: 'slick' | 'rain';
      dice?: [number, number] | number[];
      released?: boolean;
      direction?: number;
      from?: HexCoord;
      to?: HexCoord;
      outcome?: MoveOutcome;
      reason?: string;
    }
  | {
      type: 'launch_rolled';
      pilotId: string;
      dice: [number, number] | number[];
      sum: number;
      launched: boolean;
      gear: number;
      from: HexCoord;
      to: HexCoord;
      crossedFinish?: boolean;
    }
  | {
      type: 'car_moved';
      pilotId: string;
      gear: number;
      useBrake?: boolean;
      direction: number;
      steps: number;
      from: HexCoord;
      to: HexCoord;
      path: HexCoord[];
      outcome: MoveOutcome;
      wearDelta?: WearDelta;
    }
  | {
      type: 'lap_completed';
      pilotId: string;
      lap: number;
      totalLaps: number;
      tiresWearDelta: number;
      finishedRace: boolean;
    }
  | {
      type: 'collision';
      pilotId: string;
      targetPilotId: string;
      highSpeed: boolean;
      triggeredRestart: boolean;
      wearDelta?: WearDelta;
      targetWearDelta?: WearDelta;
    }
  | {
      type: 'gravel_trap';
      pilotId: string;
      highSpeed: boolean;
      gravelExitHex: HexCoord;
      gravelDir: number;
      wearDelta?: WearDelta;
    }
  | {
      type: 'oil_spin';
      pilotId: string;
      to: HexCoord;
    }
  | {
      type: 'oil_straightened';
      pilotId: string;
      direction: number;
      to: HexCoord;
    }
  | {
      type: 'gravel_returned';
      pilotId: string;
      from: HexCoord;
      to: HexCoord;
      direction: number;
      outcome: MoveOutcome;
    }
  | {
      type: 'stayed_stopped';
      pilotId: string;
      to: HexCoord;
      reason: string;
    }
  | {
      type: 'restart_triggered';
      pilotId: string;
      restartCount: number;
      causadorAbandoned: boolean;
      gridOrder: string[];
    }
  | {
      type: 'car_abandoned';
      pilotId: string;
      reason: 'suspension' | 'tires' | 'no_reserve_car' | 'manual';
      abandonOrder: number;
    }
  | { type: 'race_finished'; standings: Standing[]; reason: string }
  | { type: 'race_paused' }
  | { type: 'race_resumed'; phase: 'starting' | 'racing' }
  | {
      type: 'undo_applied';
      revertedSeq: number;
      undoDepth: number;
      revertedEventsCount: number;
      reason?: string;
    }
  | { type: 'pilot_transfer_created'; pilotId: string }
  | { type: 'pilot_transferred'; pilotId: string }
  | { type: 'pilot_abandoned'; pilotId: string; reason: string }
  | { type: 'race_canceled' }
  | { type: 'new_race_ready' }
  | { type: 'room_reset' }
  | { type: 'save_loaded'; phase: 'seat_claim' | 'finished'; trackId: string; trackName: string }
  | { type: 'seat_claimed'; pilotId: string }
  | { type: 'seat_released'; pilotId: string };

export type WsClientFrame =
  | { type: 'auth'; token: string }
  | { type: 'auth'; role: 'host' }
  | { type: 'ping' }
  | { type: 'resync'; sinceSeq: number };

export interface IntentFrame {
  type: 'intent';
  pilotId: string;
  actionId: string | null;
  preview?: IntentPreview | null;
}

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
  | IntentFrame
  | { type: 'auth_ok'; role: 'pilot' | 'host'; pilotId?: string }
  | { type: 'error'; error: ErrorDetail }
  | { type: 'pong' }
  | { type: 'ui_changed'; slots: UiSlots }
  | {
      type: 'network_changed';
      activeIp: string;
      playUrl: string;
      lanUrls: string[];
      offline: boolean;
    }
  | { type: 'shutdown'; message: string }
  | {
      type: 'resync';
      currentSeq: number;
      oldestSeq: number;
      truncated: boolean;
      transitions: EventTransition[];
      room?: RoomSnapshot;
    };

import type {
  CarStatus,
  GameEvent,
  HexCoord,
  RoomSnapshot,
  TrackDefinition,
  WsServerFrame,
} from '../shared/protocol';
import type { BoardAudio } from './boardAudio';

export const STEP_DURATION_MS = 150;
const TICK_INTERVAL_MS = 15;

export function isReducedMotionPreferred(): boolean {
  return (
    typeof window !== 'undefined' &&
    typeof window.matchMedia === 'function' &&
    window.matchMedia('(prefers-reduced-motion: reduce)').matches
  );
}

export interface SlidingCarOverride {
  pilotId: string;
  q: number;
  r: number;
  direction: number;
  gear: number;
  status: CarStatus;
}

export interface ChoreographyCallbacks {
  getAudio: () => BoardAudio;
  isSfxEnabled: () => boolean;
  getRoom: () => RoomSnapshot | null;
  getTrack: () => TrackDefinition | null;
  onSlideFrame: (override: SlidingCarOverride | null) => void;
  onClearIntent: () => void;
  onCollisionImpact?: () => void;
  onClearShake?: () => void;
}

export interface BoardChoreography {
  handleStateUpdate: (
    frame: Extract<WsServerFrame, { type: 'state_update' }>,
    commitFinal: () => void,
  ) => void;
  cancelAndCommitPending: () => void;
  dispose: () => void;
}

function easeInOutQuad(t: number): number {
  return t < 0.5 ? 2 * t * t : 1 - Math.pow(-2 * t + 2, 2) / 2;
}

function invertEaseInOutQuad(p: number): number {
  const clamped = Math.max(0, Math.min(1, p));
  if (clamped <= 0.5) {
    return Math.sqrt(clamped / 2);
  }
  return 1 - Math.sqrt((1 - clamped) / 2);
}

function buildWaypoints(from: HexCoord, path: HexCoord[]): HexCoord[] {
  if (path.length === 0) return [];
  const first = path[0];
  if (first.q === from.q && first.r === from.r) {
    return path.length >= 2 ? path : [];
  }
  return [from, ...path];
}

function interpolateWaypoints(waypoints: HexCoord[], easedProgress: number): { q: number; r: number } {
  const steps = waypoints.length - 1;
  if (steps <= 0) {
    return { q: waypoints[0].q, r: waypoints[0].r };
  }
  const scaled = Math.max(0, Math.min(1, easedProgress)) * steps;
  const segIndex = Math.min(steps - 1, Math.floor(scaled));
  const localT = scaled - segIndex;
  const a = waypoints[segIndex];
  const b = waypoints[segIndex + 1];
  return {
    q: a.q + (b.q - a.q) * localT,
    r: a.r + (b.r - a.r) * localT,
  };
}

function findFinishCrossingStep(
  waypoints: HexCoord[],
  track: TrackDefinition | null,
): number | null {
  if (!track || track.finishEdges.length === 0) return null;
  for (let i = 0; i < waypoints.length - 1; i++) {
    const a = waypoints[i];
    const b = waypoints[i + 1];
    const crossed = track.finishEdges.some(
      (fe) => fe.from.q === a.q && fe.from.r === a.r && fe.to.q === b.q && fe.to.r === b.r,
    );
    if (crossed) return i;
  }
  return null;
}

export function playEventCue(ev: GameEvent, audio: BoardAudio): void {
  switch (ev.type) {
    case 'car_moved': {
      const intensity = Math.max(0.15, Math.min(1, ev.gear / 6));
      audio.playCue('engine', { intensity });
      if (ev.useBrake) {
        audio.playCue('brake');
      }
      break;
    }
    case 'collision':
      audio.playCue('collision', { variant: ev.highSpeed ? 'high' : 'low' });
      break;
    case 'gravel_trap':
      audio.playCue('gravel');
      break;
    case 'oil_spin':
      audio.playCue('oil_spin');
      break;
    case 'lap_completed':
      audio.playCue('lap_complete');
      break;
    case 'launch_rolled':
      audio.playCue('launch_dice');
      audio.playCue(ev.launched ? 'launch_go' : 'launch_stall');
      break;
    case 'race_finished':
      audio.playCue('race_finish');
      break;
    case 'weather_routine':
      if (ev.weather === 'rain') {
        audio.playCue('rain');
      }
      break;
    case 'pit_action':
      audio.playCue('pit_stop');
      break;
    case 'car_abandoned':
    case 'pilot_abandoned':
      audio.playCue('abandon');
      break;
    default:
      break;
  }
}

export function playStateUpdateSfx(events: GameEvent[], audio: BoardAudio): void {
  if (events.some((ev) => ev.type === 'undo_applied' || ev.type === 'save_loaded')) {
    return;
  }
  for (const ev of events) {
    playEventCue(ev, audio);
  }
}

interface ActiveSequence {
  intervalId: ReturnType<typeof setInterval>;
  arrivalTimerId: ReturnType<typeof setTimeout>;
  lapTimerId: ReturnType<typeof setTimeout> | null;
  commitFinal: () => void;
}

export function createBoardChoreography(callbacks: ChoreographyCallbacks): BoardChoreography {
  let active: ActiveSequence | null = null;

  function clearActiveTimers(seq: ActiveSequence): void {
    clearInterval(seq.intervalId);
    clearTimeout(seq.arrivalTimerId);
    if (seq.lapTimerId !== null) {
      clearTimeout(seq.lapTimerId);
    }
  }

  function cancelAndCommitPending(): void {
    if (!active) return;
    const seq = active;
    active = null;
    clearActiveTimers(seq);
    callbacks.onSlideFrame(null);
    seq.commitFinal();
  }

  function dispose(): void {
    if (!active) return;
    const seq = active;
    active = null;
    clearActiveTimers(seq);
  }

  function handleStateUpdate(
    frame: Extract<WsServerFrame, { type: 'state_update' }>,
    commitFinal: () => void,
  ): void {
    cancelAndCommitPending();
    callbacks.onClearIntent();

    const blockedByHostEvent = frame.events.some(
      (ev) => ev.type === 'undo_applied' || ev.type === 'save_loaded',
    );
    const reducedMotion = isReducedMotionPreferred();
    const hasCollision = frame.events.some((ev) => ev.type === 'collision');
    const prevRoom = callbacks.getRoom();
    const moveEvent = frame.events.find(
      (ev): ev is Extract<GameEvent, { type: 'car_moved' }> => ev.type === 'car_moved',
    );
    const waypoints = moveEvent ? buildWaypoints(moveEvent.from, moveEvent.path) : [];

    if (blockedByHostEvent || reducedMotion || !prevRoom || !moveEvent || waypoints.length < 2) {
      commitFinal();
      if (blockedByHostEvent) {
        callbacks.onClearShake?.();
      } else {
        if (hasCollision && !reducedMotion) {
          callbacks.onCollisionImpact?.();
        }
        if (callbacks.isSfxEnabled()) {
          playStateUpdateSfx(frame.events, callbacks.getAudio());
        }
      }
      return;
    }

    const steps = waypoints.length - 1;
    const durationMs = steps * STEP_DURATION_MS;
    const startMs = Date.now();

    // t = 0: render car at move origin with engaged gear/direction and play movement cues.
    callbacks.onSlideFrame({
      pilotId: moveEvent.pilotId,
      q: waypoints[0].q,
      r: waypoints[0].r,
      direction: moveEvent.direction,
      gear: moveEvent.gear,
      status: 'racing',
    });
    if (callbacks.isSfxEnabled()) {
      playEventCue(moveEvent, callbacks.getAudio());
    }

    const lapEvents = frame.events.filter((ev) => ev.type === 'lap_completed');
    const crossingStep = lapEvents.length > 0
      ? findFinishCrossingStep(waypoints, callbacks.getTrack())
      : null;

    let lapTimerId: ReturnType<typeof setTimeout> | null = null;
    const scheduleLapMidSlide = crossingStep !== null;
    if (crossingStep !== null) {
      const easedTarget = (crossingStep + 0.5) / steps;
      const timeFraction = invertEaseInOutQuad(easedTarget);
      const lapDelayMs = Math.max(1, Math.min(durationMs - 1, Math.round(timeFraction * durationMs)));
      lapTimerId = setTimeout(() => {
        if (callbacks.isSfxEnabled()) {
          const audio = callbacks.getAudio();
          for (const lapEv of lapEvents) {
            playEventCue(lapEv, audio);
          }
        }
      }, lapDelayMs);
    }

    const intervalId = setInterval(() => {
      const elapsed = Date.now() - startMs;
      if (elapsed >= durationMs) return;
      const t = Math.max(0, Math.min(1, elapsed / durationMs));
      const pos = interpolateWaypoints(waypoints, easeInOutQuad(t));
      callbacks.onSlideFrame({
        pilotId: moveEvent.pilotId,
        q: pos.q,
        r: pos.r,
        direction: moveEvent.direction,
        gear: moveEvent.gear,
        status: 'racing',
      });
    }, TICK_INTERVAL_MS);

    const arrivalTimerId = setTimeout(() => {
      if (!active || active.arrivalTimerId !== arrivalTimerId) return;
      const seq = active;
      active = null;
      clearActiveTimers(seq);
      callbacks.onSlideFrame(null);
      commitFinal();
      if (frame.events.some((ev) => ev.type === 'collision')) {
        callbacks.onCollisionImpact?.();
      }
      if (callbacks.isSfxEnabled()) {
        const audio = callbacks.getAudio();
        for (const ev of frame.events) {
          if (ev.type === 'car_moved') continue;
          if (scheduleLapMidSlide && ev.type === 'lap_completed') continue;
          playEventCue(ev, audio);
        }
      }
    }, durationMs);

    active = {
      intervalId,
      arrivalTimerId,
      lapTimerId,
      commitFinal,
    };
  }

  return {
    handleStateUpdate,
    cancelAndCommitPending,
    dispose,
  };
}

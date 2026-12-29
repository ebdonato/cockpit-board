import type {
  CarStatus,
  GameEvent,
  HexCoord,
  RoomSnapshot,
  TrackDefinition,
  WsServerFrame,
} from '../shared/protocol';
import type { AudioCue, BoardAudio } from './boardAudio';
import { gravelRestAxialCoord } from './hex';

export const STEP_DURATION_MS = 150;
const TICK_INTERVAL_MS = 15;
const LAUNCH_OUTCOME_DELAY_MS = 220;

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

interface ActiveSequence {
  intervalId: ReturnType<typeof setInterval>;
  arrivalTimerId: ReturnType<typeof setTimeout>;
  lapTimerId: ReturnType<typeof setTimeout> | null;
  events: GameEvent[];
  lapPlayed: boolean;
  hasCollision: boolean;
  commitFinal: () => void;
  triggerImpact?: () => void;
}

interface PendingDelayedCue {
  timerId: ReturnType<typeof setTimeout>;
  cue: AudioCue;
}

export function createBoardChoreography(callbacks: ChoreographyCallbacks): BoardChoreography {
  let active: ActiveSequence | null = null;
  let pendingDelayedCues: PendingDelayedCue[] = [];

  function clearActiveTimers(seq: ActiveSequence): void {
    clearInterval(seq.intervalId);
    clearTimeout(seq.arrivalTimerId);
    if (seq.lapTimerId !== null) {
      clearTimeout(seq.lapTimerId);
    }
  }

  function clearDelayedCues(): void {
    for (const item of pendingDelayedCues) {
      clearTimeout(item.timerId);
    }
    pendingDelayedCues = [];
  }

  function flushDelayedCues(): void {
    if (pendingDelayedCues.length === 0) return;
    const toFlush = pendingDelayedCues;
    pendingDelayedCues = [];
    for (const item of toFlush) {
      clearTimeout(item.timerId);
    }
    if (!callbacks.isSfxEnabled()) return;
    const audio = callbacks.getAudio();
    for (const item of toFlush) {
      audio.playCue(item.cue);
    }
  }

  function scheduleDelayedCue(cue: AudioCue, delayMs: number): void {
    const entry: PendingDelayedCue = {
      cue,
      timerId: setTimeout(() => {
        pendingDelayedCues = pendingDelayedCues.filter((item) => item !== entry);
        if (callbacks.isSfxEnabled()) {
          callbacks.getAudio().playCue(entry.cue);
        }
      }, delayMs),
    };
    pendingDelayedCues.push(entry);
  }

  function playLiveEventCue(ev: GameEvent, audio: BoardAudio, deferLaunchOutcome: boolean): void {
    if (ev.type === 'launch_rolled' && deferLaunchOutcome) {
      audio.playCue('launch_dice');
      scheduleDelayedCue(ev.launched ? 'launch_go' : 'launch_stall', LAUNCH_OUTCOME_DELAY_MS);
      return;
    }
    playEventCue(ev, audio);
  }

  function completeSequence(seq: ActiveSequence, deferLaunchOutcome: boolean): void {
    clearActiveTimers(seq);
    callbacks.onSlideFrame(null);
    seq.commitFinal();
    if (seq.hasCollision && !isReducedMotionPreferred()) {
      seq.triggerImpact?.();
    }
    if (callbacks.isSfxEnabled()) {
      const audio = callbacks.getAudio();
      for (const ev of seq.events) {
        if (ev.type === 'car_moved') continue;
        if (seq.lapPlayed && ev.type === 'lap_completed') continue;
        playLiveEventCue(ev, audio, deferLaunchOutcome);
      }
    }
  }

  function finishPendingSequence(): void {
    flushDelayedCues();
    if (!active) return;
    const seq = active;
    active = null;
    completeSequence(seq, false);
  }

  function cancelAndCommitPending(): void {
    clearDelayedCues();
    if (!active) return;
    const seq = active;
    active = null;
    clearActiveTimers(seq);
    callbacks.onSlideFrame(null);
    seq.commitFinal();
  }

  function dispose(): void {
    clearDelayedCues();
    if (!active) return;
    const seq = active;
    active = null;
    clearActiveTimers(seq);
  }

  function handleStateUpdate(
    frame: Extract<WsServerFrame, { type: 'state_update' }>,
    commitFinal: () => void,
  ): void {
    const blockedByHostEvent = frame.events.some(
      (ev) => ev.type === 'undo_applied' || ev.type === 'save_loaded',
    );
    if (blockedByHostEvent) {
      cancelAndCommitPending();
    } else {
      finishPendingSequence();
    }
    callbacks.onClearIntent();

    const reducedMotion = isReducedMotionPreferred();
    const hasCollision = frame.events.some((ev) => ev.type === 'collision');
    const prevRoom = callbacks.getRoom();
    const moveEvent = frame.events.find(
      (ev): ev is Extract<GameEvent, { type: 'car_moved' }> => ev.type === 'car_moved',
    );
    const gravelRetEvent = !moveEvent
      ? frame.events.find(
          (ev): ev is Extract<GameEvent, { type: 'gravel_returned' }> => ev.type === 'gravel_returned',
        )
      : undefined;

    const track = callbacks.getTrack();
    const isPlayableCell = track
      ? (q: number, r: number) => track.cells.some((c) => c.q === q && c.r === r)
      : undefined;

    let animPilotId: string | null = null;
    let animDirection = 0;
    let animGear = 0;
    let waypoints: HexCoord[] = [];
    let crossingWaypoints: HexCoord[] = [];

    if (moveEvent) {
      animPilotId = moveEvent.pilotId;
      animDirection = moveEvent.direction;
      animGear = moveEvent.gear;
      if (moveEvent.outcome === 'gravel') {
        const raw = moveEvent.path.length > 0 ? buildWaypoints(moveEvent.from, moveEvent.path) : [];
        const baseWaypoints = raw.length > 0 ? raw : [moveEvent.from];
        const finalCar = frame.room.race?.cars.find((c) => c.pilotId === moveEvent.pilotId);
        const gravelTrap = frame.events.find(
          (ev): ev is Extract<GameEvent, { type: 'gravel_trap' }> =>
            ev.type === 'gravel_trap' && ev.pilotId === moveEvent.pilotId,
        );
        const exitHex = finalCar?.gravelExitHex ?? gravelTrap?.gravelExitHex ?? moveEvent.to;
        const gravelDir = finalCar?.gravelDir ?? gravelTrap?.gravelDir ?? moveEvent.direction;
        const restCoord = gravelRestAxialCoord(exitHex, finalCar?.gravelHex, gravelDir, isPlayableCell);
        waypoints = [...baseWaypoints, restCoord];
      } else {
        waypoints = buildWaypoints(moveEvent.from, moveEvent.path);
      }
      crossingWaypoints = waypoints;
    } else if (gravelRetEvent && prevRoom) {
      const prevCar = prevRoom.race?.cars.find((c) => c.pilotId === gravelRetEvent.pilotId);
      const startCoord = gravelRestAxialCoord(
        prevCar?.gravelExitHex ?? gravelRetEvent.from,
        prevCar?.gravelHex,
        prevCar?.gravelDir,
        isPlayableCell,
      );
      animPilotId = gravelRetEvent.pilotId;
      animDirection = gravelRetEvent.direction;
      animGear = 1;
      waypoints = [startCoord, gravelRetEvent.to];
      crossingWaypoints = [gravelRetEvent.from, gravelRetEvent.to];
    }

    if (blockedByHostEvent || reducedMotion || !prevRoom || !animPilotId || waypoints.length < 2) {
      commitFinal();
      if (blockedByHostEvent) {
        callbacks.onClearShake?.();
      } else {
        if (hasCollision && !reducedMotion) {
          callbacks.onCollisionImpact?.();
        }
        if (callbacks.isSfxEnabled()) {
          const audio = callbacks.getAudio();
          for (const ev of frame.events) {
            playLiveEventCue(ev, audio, true);
          }
        }
      }
      return;
    }

    const steps = waypoints.length - 1;
    const durationMs = steps * STEP_DURATION_MS;
    const startMs = Date.now();
    const slidePilotId = animPilotId;

    // t = 0: render car at origin with engaged gear/direction and play movement cues.
    callbacks.onSlideFrame({
      pilotId: slidePilotId,
      q: waypoints[0].q,
      r: waypoints[0].r,
      direction: animDirection,
      gear: animGear,
      status: 'racing',
    });
    if (moveEvent && callbacks.isSfxEnabled()) {
      playEventCue(moveEvent, callbacks.getAudio());
    }

    const lapEvents = frame.events.filter((ev) => ev.type === 'lap_completed');
    const crossingStep = lapEvents.length > 0
      ? findFinishCrossingStep(crossingWaypoints, track)
      : null;

    let lapTimerId: ReturnType<typeof setTimeout> | null = null;
    if (crossingStep !== null) {
      const easedTarget = (crossingStep + 0.5) / steps;
      const timeFraction = invertEaseInOutQuad(easedTarget);
      const lapDelayMs = Math.max(1, Math.min(durationMs - 1, Math.round(timeFraction * durationMs)));
      lapTimerId = setTimeout(() => {
        if (active && active.lapTimerId === lapTimerId) {
          active.lapPlayed = true;
        }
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
        pilotId: slidePilotId,
        q: pos.q,
        r: pos.r,
        direction: animDirection,
        gear: animGear,
        status: 'racing',
      });
    }, TICK_INTERVAL_MS);

    const arrivalTimerId = setTimeout(() => {
      if (!active || active.arrivalTimerId !== arrivalTimerId) return;
      const seq = active;
      active = null;
      completeSequence(seq, true);
    }, durationMs);

    active = {
      intervalId,
      arrivalTimerId,
      lapTimerId,
      events: frame.events,
      lapPlayed: false,
      hasCollision,
      commitFinal,
      triggerImpact: callbacks.onCollisionImpact,
    };
  }

  return {
    handleStateUpdate,
    cancelAndCommitPending,
    dispose,
  };
}

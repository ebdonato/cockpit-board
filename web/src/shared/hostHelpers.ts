import type {
  FinishRule,
  HostNetworkResponse,
  RoomPhase,
  RoomSnapshot,
  ServerInfo,
  TrackValidationError,
  TurnOrderMode,
} from './protocol';

export type PendingHostConfirm =
  | null
  | { kind: 'finish_early' }
  | { kind: 'cancel' }
  | { kind: 'reset' }
  | { kind: 'abandon'; pilotId: string; pilotName: string }
  | { kind: 'load_save'; filename: string; rawJson: string }
  | { kind: 'shutdown' };

export function extractValidationErrors(details: unknown): TrackValidationError[] {
  if (!details || typeof details !== 'object') return [];
  const raw = (details as { errors?: unknown }).errors;
  if (!Array.isArray(raw)) return [];
  return raw.filter(
    (item): item is TrackValidationError =>
      typeof item === 'object' &&
      item !== null &&
      typeof (item as TrackValidationError).code === 'string' &&
      typeof (item as TrackValidationError).message === 'string',
  );
}

export function formatTurnOrder(mode: TurnOrderMode): string {
  return mode === 'fixed' ? 'Fixa (ordem do grid)' : 'Dinâmica (por rodada)';
}

export function formatFinishRule(rule: FinishRule): string {
  return rule === 'all_finish'
    ? 'Até todos terminarem ou abandonarem'
    : 'Ao 1º colocado cruzar a Linha de Chegada';
}

export function formatPhaseLabel(phase: RoomPhase): string {
  switch (phase) {
    case 'lobby':
      return 'Lobby';
    case 'starting':
      return 'Largada';
    case 'racing':
      return 'Em Corrida';
    case 'paused':
      return 'Corrida Pausada';
    case 'seat_claim':
      return 'Retomada de Assentos';
    case 'finished':
      return 'Encerrada';
  }
}

export function mergeNetworkIntoServerInfo(
  curr: ServerInfo | null,
  net: Pick<HostNetworkResponse, 'activeIp' | 'playUrl' | 'lanUrls' | 'offline'>,
): ServerInfo | null {
  if (!curr) return curr;
  return {
    ...curr,
    activeIp: net.activeIp,
    playUrl: net.playUrl,
    lanUrls: net.lanUrls,
    offline: net.offline,
  };
}

export function countActiveSeatClaims(room: RoomSnapshot | null) {
  const race = room?.race ?? null;
  const activeSeatCars = race
    ? race.cars.filter((c) => c.status !== 'finished' && c.status !== 'abandoned')
    : [];
  const claimedActiveSeatCount = room
    ? activeSeatCars.filter((c) => room.pilots.find((p) => p.id === c.pilotId)?.seatClaimed).length
    : 0;
  const allActiveSeatsClaimed =
    activeSeatCars.length > 0 && claimedActiveSeatCount === activeSeatCars.length;
  return { activeSeatCars, claimedActiveSeatCount, allActiveSeatsClaimed };
}

import type { PilotSummary } from '../../shared/protocol';

/** One Piloto per new Equipe (Lutus, Purple Cow, Maria Chave, Alpino), in canonical order. */
export const NEW_EQUIPE_PILOTS: PilotSummary[] = [
  { id: 'pilot-1', name: 'Jim', color: 'black', connected: true, seatClaimed: true },
  { id: 'pilot-2', name: 'Graham', color: 'purple', connected: true, seatClaimed: true },
  { id: 'pilot-3', name: 'Jackie', color: 'pink', connected: true, seatClaimed: true },
  { id: 'pilot-4', name: 'Jochen', color: 'brown', connected: false, seatClaimed: true },
];

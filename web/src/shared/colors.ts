import type { CarColor } from './protocol';

/**
 * An Equipe: the exclusive identity of a Piloto's car, made of a team name and a color.
 * The wire id stays the color (`CarColor`); the team name is presentation only.
 */
export interface CarColorSpec {
  id: CarColor;
  /** Equipe name shown everywhere the car is identified (e.g. "Ferraro"). */
  team: string;
  /** PT-BR color name, kept as a secondary attribute of the Equipe. */
  colorName: string;
  hex: string;
  text: string;
}

/** Official Equipes in canonical order (used for listing and "first free" default). */
export const CAR_COLORS: readonly CarColorSpec[] = [
  { id: 'red', team: 'Ferraro', colorName: 'Vermelho', hex: '#dc2626', text: '#ffffff' },
  { id: 'blue', team: 'Willano', colorName: 'Azul', hex: '#2563eb', text: '#ffffff' },
  { id: 'yellow', team: 'Renoude', colorName: 'Amarelo', hex: '#eab308', text: '#0f172a' },
  { id: 'orange', team: 'Mequiloren', colorName: 'Laranja', hex: '#ea580c', text: '#ffffff' },
  { id: 'black', team: 'Lutus', colorName: 'Preto', hex: '#18181b', text: '#ffffff' },
  { id: 'white', team: 'Raza', colorName: 'Branco', hex: '#f8fafc', text: '#0f172a' },
  { id: 'purple', team: 'Purple Cow', colorName: 'Roxo', hex: '#7c3aed', text: '#ffffff' },
  { id: 'pink', team: 'Maria Chave', colorName: 'Rosa', hex: '#ec4899', text: '#ffffff' },
  { id: 'brown', team: 'Alpino', colorName: 'Marrom', hex: '#92400e', text: '#ffffff' },
  { id: 'green', team: 'Jaguatirica', colorName: 'Verde', hex: '#16a34a', text: '#ffffff' },
] as const;

export function getCarColorSpec(id: CarColor): CarColorSpec {
  return CAR_COLORS.find((c) => c.id === id) ?? CAR_COLORS[0];
}

/** "Piloto · Equipe" label used in lists and classifications (e.g. "Ayrton · Ferraro"). */
export function pilotEquipeLabel(pilotName: string, color: CarColor): string {
  return `${pilotName} · ${getCarColorSpec(color).team}`;
}

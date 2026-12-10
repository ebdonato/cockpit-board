import type { CarColor } from './protocol';

/**
 * An Equipe: the exclusive identity of a Piloto's car, made of a team name and a color.
 * The wire id stays the color (`CarColor`); the team name is presentation only.
 */
export interface EquipeSpec {
  id: CarColor;
  /** Equipe name shown everywhere the car is identified (e.g. "Ferraro"). */
  equipeName: string;
  /** PT-BR color name, kept as a secondary attribute of the Equipe. */
  colorName: string;
  hex: string;
  text: string;
}

/** Official Equipes in canonical order (used for listing and "first free" default). */
export const EQUIPES: readonly EquipeSpec[] = [
  { id: 'red', equipeName: 'Ferraro', colorName: 'Vermelho', hex: '#dc2626', text: '#ffffff' },
  { id: 'blue', equipeName: 'Willano', colorName: 'Azul', hex: '#2563eb', text: '#ffffff' },
  { id: 'yellow', equipeName: 'Renoude', colorName: 'Amarelo', hex: '#eab308', text: '#0f172a' },
  { id: 'orange', equipeName: 'Mequiloren', colorName: 'Laranja', hex: '#ea580c', text: '#ffffff' },
  { id: 'black', equipeName: 'Lutus', colorName: 'Preto', hex: '#18181b', text: '#ffffff' },
  { id: 'white', equipeName: 'Raza', colorName: 'Branco', hex: '#f8fafc', text: '#0f172a' },
  { id: 'purple', equipeName: 'Purple Cow', colorName: 'Roxo', hex: '#7c3aed', text: '#ffffff' },
  { id: 'pink', equipeName: 'Maria Chave', colorName: 'Rosa', hex: '#ec4899', text: '#ffffff' },
  { id: 'brown', equipeName: 'Alpino', colorName: 'Marrom', hex: '#92400e', text: '#ffffff' },
  { id: 'green', equipeName: 'Jaguatirica', colorName: 'Verde', hex: '#16a34a', text: '#ffffff' },
  { id: 'gray', equipeName: 'Merelles', colorName: 'Cinza', hex: '#6b7280', text: '#ffffff' },
] as const;

export function getEquipe(id: CarColor): EquipeSpec {
  return EQUIPES.find((c) => c.id === id) ?? EQUIPES[0];
}

/** "Piloto · Equipe" label used in lists and classifications (e.g. "Ayrton · Ferraro"). */
export function pilotEquipeLabel(pilotName: string, color: CarColor): string {
  return `${pilotName} · ${getEquipe(color).equipeName}`;
}

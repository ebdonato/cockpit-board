import type { CarColor } from './protocol';

export interface CarColorSpec {
  id: CarColor;
  name: string;
  hex: string;
  text: string;
}

export const CAR_COLORS: readonly CarColorSpec[] = [
  { id: 'blue', name: 'Azul', hex: '#2563eb', text: '#ffffff' },
  { id: 'red', name: 'Vermelho', hex: '#dc2626', text: '#ffffff' },
  { id: 'yellow', name: 'Amarelo', hex: '#eab308', text: '#0f172a' },
  { id: 'green', name: 'Verde', hex: '#16a34a', text: '#ffffff' },
  { id: 'orange', name: 'Laranja', hex: '#ea580c', text: '#ffffff' },
  { id: 'white', name: 'Branco', hex: '#f8fafc', text: '#0f172a' },
] as const;

export function getCarColorSpec(id: CarColor): CarColorSpec {
  return CAR_COLORS.find((c) => c.id === id) ?? CAR_COLORS[0];
}

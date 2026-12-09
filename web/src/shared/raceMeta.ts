import type { MoveOutcome, RepairTrack, TireType, WearDelta, WeatherType } from './protocol';

export const GEAR_LABELS = ['PM', '1ª', '2ª', '3ª', '4ª', '5ª', '6ª'] as const;
export const GEAR_SPEEDS = [0, 50, 100, 150, 200, 250, 300] as const;

export function formatGear(gear: number): string {
  return GEAR_LABELS[gear] ?? 'PM';
}

export function formatSpeed(gear: number): number {
  return GEAR_SPEEDS[gear] ?? 0;
}

export function formatTireName(tire: TireType): string {
  if (tire === 'slick') return 'Slick';
  if (tire === 'rain') return 'Biscoito';
  return '—';
}

export function formatTireShort(tire: TireType): string {
  if (tire === 'slick') return 'SLK';
  if (tire === 'rain') return 'BIS';
  return '—';
}

export function formatWeatherName(weather: WeatherType): string {
  if (weather === 'sun') return 'Sol';
  if (weather === 'rain') return 'Chuva';
  return 'Aguardando';
}

export interface OutcomeMeta {
  label: string;
  short: string;
  color: string;
  tone: 'ok' | 'pit' | 'warn' | 'danger';
  isDanger: boolean;
}

export function getOutcomeMeta(outcome?: MoveOutcome, causesAbandonment = false): OutcomeMeta {
  if (causesAbandonment) {
    return {
      label: 'Abandono',
      short: 'Abandono',
      color: '#ef4444',
      tone: 'danger',
      isDanger: true,
    };
  }
  switch (outcome) {
    case 'boxes':
      return { label: 'Boxes', short: 'Boxes', color: '#c084fc', tone: 'pit', isDanger: false };
    case 'oil':
      return {
        label: 'Mancha de Óleo',
        short: 'Mancha de Óleo',
        color: '#f59e0b',
        tone: 'warn',
        isDanger: false,
      };
    case 'gravel':
      return { label: 'Brita', short: 'Brita', color: '#ef4444', tone: 'danger', isDanger: true };
    case 'collision':
      return {
        label: 'Batida',
        short: 'Batida',
        color: '#ef4444',
        tone: 'danger',
        isDanger: true,
      };
    case 'finish':
      return { label: 'Volta+', short: 'Volta+', color: '#38bdf8', tone: 'ok', isDanger: false };
    case 'track':
    default:
      return { label: 'Livre', short: 'Livre', color: '#22c55e', tone: 'ok', isDanger: false };
  }
}

export function formatWearDelta(wd?: WearDelta): string {
  if (!wd) return '';
  const parts: string[] = [];
  if (wd.suspension) parts.push(`+${wd.suspension} Susp.`);
  if (wd.tires) parts.push(`+${wd.tires} Pneus`);
  if (wd.spoiler) parts.push(`+${wd.spoiler} Spoiler`);
  if (wd.brakes) parts.push(`+${wd.brakes} Freios`);
  return parts.join(' · ');
}

export function formatAngleLabel(deg: number): string {
  if (deg === 0) return '0°';
  return deg > 0 ? `+${deg}°` : `${deg}°`;
}

export const DIRECTION_LABELS = [
  'Dir. 0 (0°)',
  'Dir. 1 (60°)',
  'Dir. 2 (120°)',
  'Dir. 3 (180°)',
  'Dir. 4 (240°)',
  'Dir. 5 (300°)',
] as const;

export function formatDirectionShort(dir: number): string {
  const norm = ((dir % 6) + 6) % 6;
  return `D${norm}`;
}

export function formatAbandonReason(reason: 'suspension' | 'tires' | 'no_reserve_car' | 'manual'): string {
  switch (reason) {
    case 'suspension':
      return 'Suspensão 10';
    case 'tires':
      return 'Pneus 7';
    case 'no_reserve_car':
      return 'Sem Carro Reserva';
    case 'manual':
      return 'Abandono manual';
  }
}

export function formatRepairTrackName(track: RepairTrack): string {
  switch (track) {
    case 'suspension':
      return 'Suspensão';
    case 'tires':
      return 'Pneus';
    case 'spoiler':
      return 'Spoiler';
    case 'brakes':
      return 'Freios';
  }
}

export function formatWearValue(track: RepairTrack, val: number): string {
  if ((track === 'spoiler' || track === 'brakes') && val >= 4) {
    return '>3';
  }
  return String(val);
}

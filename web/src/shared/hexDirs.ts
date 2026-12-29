import type { HexCoord } from './protocol';

export const AXIAL_DIRS: ReadonlyArray<{ dq: number; dr: number }> = [
  { dq: 1, dr: 0 }, // 0
  { dq: 0, dr: 1 }, // 1
  { dq: -1, dr: 1 }, // 2
  { dq: -1, dr: 0 }, // 3
  { dq: 0, dr: -1 }, // 4
  { dq: 1, dr: -1 }, // 5
];

export function dirBetween(a: HexCoord, b: HexCoord): number {
  const dq = b.q - a.q;
  const dr = b.r - a.r;
  for (let i = 0; i < AXIAL_DIRS.length; i++) {
    if (AXIAL_DIRS[i].dq === dq && AXIAL_DIRS[i].dr === dr) {
      return i;
    }
  }
  return -1;
}

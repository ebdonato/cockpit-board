import { AXIAL_DIRS, dirBetween } from '../shared/hexDirs';
import type { HexCoord, TrackDefinition, TrackOrientation } from '../shared/protocol';

export { AXIAL_DIRS, dirBetween };

export const HEX_R = 18;
export const INTERNAL_WALL_GRAVEL_RATIO = 0.44;

export interface Point2D {
  x: number;
  y: number;
}

export interface SharedEdgeGeometry {
  p1: Point2D;
  p2: Point2D;
  pa: Point2D;
  pb: Point2D;
}

export interface ViewBoxRect {
  minX: number;
  minY: number;
  width: number;
  height: number;
}

const SQRT3 = Math.sqrt(3);

export function cellKey(q: number, r: number): string {
  return `${q},${r}`;
}

export function hexToPixel(q: number, r: number, orientation: TrackOrientation, radius = HEX_R): Point2D {
  if (orientation === 'pointy-top') {
    return {
      x: radius * (SQRT3 * q + (SQRT3 / 2) * r),
      y: radius * 1.5 * r,
    };
  }
  return {
    x: radius * 1.5 * q,
    y: radius * ((SQRT3 / 2) * q + SQRT3 * r),
  };
}

export function hexCorners(cx: number, cy: number, orientation: TrackOrientation, radius = HEX_R): Point2D[] {
  const offsetDeg = orientation === 'pointy-top' ? -30 : 0;
  const corners: Point2D[] = [];
  for (let i = 0; i < 6; i++) {
    const rad = ((60 * i + offsetDeg) * Math.PI) / 180;
    corners.push({
      x: cx + radius * Math.cos(rad),
      y: cy + radius * Math.sin(rad),
    });
  }
  return corners;
}

export function polygonPoints(corners: ReadonlyArray<Point2D>): string {
  return corners.map((v) => `${v.x.toFixed(1)},${v.y.toFixed(1)}`).join(' ');
}

export function dirAngleDeg(dir: number, orientation: TrackOrientation): number {
  const norm = ((dir % 6) + 6) % 6;
  return orientation === 'pointy-top' ? norm * 60 : norm * 60 + 30;
}

export function sharedEdge(
  a: HexCoord,
  b: HexCoord,
  orientation: TrackOrientation,
  radius = HEX_R,
): SharedEdgeGeometry | null {
  const d = dirBetween(a, b);
  if (d < 0) return null;
  const pa = hexToPixel(a.q, a.r, orientation, radius);
  const corners = hexCorners(pa.x, pa.y, orientation, radius);
  return {
    p1: corners[d],
    p2: corners[(d + 1) % 6],
    pa,
    pb: hexToPixel(b.q, b.r, orientation, radius),
  };
}

export function rotatePoint(x: number, y: number, deg: number): Point2D {
  const rad = (deg * Math.PI) / 180;
  const cosR = Math.cos(rad);
  const sinR = Math.sin(rad);
  return {
    x: x * cosR - y * sinR,
    y: x * sinR + y * cosR,
  };
}

export function gravelRestAxialCoord(
  exitHex: HexCoord,
  gravelHex: HexCoord | undefined,
  gravelDir: number | undefined,
  isPlayableCell?: (q: number, r: number) => boolean,
): { q: number; r: number } {
  if (gravelHex) {
    return { q: gravelHex.q, r: gravelHex.r };
  }
  const d = ((gravelDir ?? 0) % 6 + 6) % 6;
  const step = { q: exitHex.q + AXIAL_DIRS[d].dq, r: exitHex.r + AXIAL_DIRS[d].dr };
  if (isPlayableCell) {
    return gravelExitPreviewAxialCoord(exitHex, step, isPlayableCell);
  }
  return {
    q: exitHex.q + AXIAL_DIRS[d].dq * INTERNAL_WALL_GRAVEL_RATIO,
    r: exitHex.r + AXIAL_DIRS[d].dr * INTERNAL_WALL_GRAVEL_RATIO,
  };
}

export function gravelExitPreviewAxialCoord(
  exitHex: HexCoord,
  gravelExitTo: HexCoord,
  isPlayableCell: (q: number, r: number) => boolean,
): { q: number; r: number } {
  if (!isPlayableCell(gravelExitTo.q, gravelExitTo.r)) {
    return { q: gravelExitTo.q, r: gravelExitTo.r };
  }
  return {
    q: exitHex.q + (gravelExitTo.q - exitHex.q) * INTERNAL_WALL_GRAVEL_RATIO,
    r: exitHex.r + (gravelExitTo.r - exitHex.r) * INTERNAL_WALL_GRAVEL_RATIO,
  };
}

export function computeViewBox(track: TrackDefinition, rotDeg: number, radius = HEX_R): ViewBoxRect {
  const ori = track.orientation;
  let minX = Infinity;
  let maxX = -Infinity;
  let minY = Infinity;
  let maxY = -Infinity;

  const expand = (x: number, y: number, pad: number) => {
    const p = rotatePoint(x, y, rotDeg);
    if (p.x - pad < minX) minX = p.x - pad;
    if (p.x + pad > maxX) maxX = p.x + pad;
    if (p.y - pad < minY) minY = p.y - pad;
    if (p.y + pad > maxY) maxY = p.y + pad;
  };

  for (const c of track.cells) {
    const p = hexToPixel(c.q, c.r, ori, radius);
    expand(p.x, p.y, radius * 3.8);
  }
  for (const b of track.visual?.weatherPointBadges ?? []) {
    const p = hexToPixel(b.badgePos.q, b.badgePos.r, ori, radius);
    expand(p.x, p.y, radius * 1.6);
  }
  for (const lb of track.visual?.labels ?? []) {
    const p = hexToPixel(lb.pos.q, lb.pos.r, ori, radius);
    expand(p.x, p.y, radius * 2.0);
  }

  if (!Number.isFinite(minX)) {
    return { minX: -100, minY: -100, width: 200, height: 200 };
  }

  return {
    minX,
    minY,
    width: maxX - minX,
    height: maxY - minY,
  };
}

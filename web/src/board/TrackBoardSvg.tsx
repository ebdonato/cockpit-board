import { useMemo } from 'react';
import { getEquipe, type EquipeSpec } from '../shared/colors';
import type { CarColor, HexCoord, TrackDefinition, TrackGridSlot } from '../shared/protocol';
import {
  HEX_R,
  cellKey,
  computeViewBox,
  dirAngleDeg,
  gravelExitPreviewAxialCoord,
  gravelRestAxialCoord,
  hexCorners,
  hexToPixel,
  polygonPoints,
  sharedEdge,
  type Point2D,
} from './hex';

export type BoardCarStatus = 'grid' | 'racing' | 'oil_spin' | 'gravel' | 'pit' | 'abandoned';

export interface BoardCarRender {
  id: string;
  name: string;
  color: CarColor;
  position: number;
  q: number;
  r: number;
  direction: number;
  gear: number;
  status: BoardCarStatus;
  gravelHex?: HexCoord;
  gravelDir?: number;
  isActiveTurn?: boolean;
}

export interface BoardIntentPreview {
  carId?: string;
  carColor: CarColor;
  from: HexCoord;
  path: HexCoord[];
  direction: number;
  label: string;
  tone: 'ok' | 'pit' | 'warn' | 'danger';
  gravelExitTo?: HexCoord;
}

export interface TrackBoardSvgProps {
  track: TrackDefinition;
  cars?: BoardCarRender[];
  activeWeatherPoint?: number | null;
  weather?: 'sun' | 'rain';
  intentPreview?: BoardIntentPreview | null;
  className?: string;
}

const GROW_DEFAULTS = {
  background: '#0a1f2e',
  gravelOuter: '#22c55e',
  gravelFill: '#0d6346',
  asphaltFill: '#8e867e',
  asphaltStroke: '#f1ede8',
  pitFill: '#78623d',
  pitStroke: '#e7d8be',
  barrierA: '#0f172a',
  barrierB: '#ffffff',
  labelFill: '#f8fafc',
  wpBadgeBg: '#dc2626',
} as const;

const INTENT_TONE_COLORS: Record<BoardIntentPreview['tone'], string> = {
  ok: '#22c55e',
  pit: '#c084fc',
  warn: '#f59e0b',
  danger: '#ef4444',
};

const CAR_BODY_PATH = 'M -12,-5.5 L 2,-5.2 L 13.5,-1.6 L 13.5,1.6 L 2,5.2 L -12,5.5 Z';
const CAR_FRONT_WING_PATH = 'M 10.5,-7.6 L 14.2,-6.5 L 14.2,6.5 L 10.5,7.6 L 9.4,5.5 L 9.4,-5.5 Z';
/** Light halo drawn behind every car so any Equipe color stays visible on the asphalt. */
const CAR_CONTRAST_OUTLINE = '#f8fafc';
/** Dark edge between the halo and the body, so light Equipes (Branco) keep a defined silhouette. */
const CAR_EDGE = '#0f172a';

const ZERO_OFFSET: Point2D = { x: 0, y: 0 };

function computeGravelOffsets(cars: BoardCarRender[], ori: TrackDefinition['orientation']): Map<string, Point2D> {
  const groups = new Map<string, BoardCarRender[]>();
  for (const car of cars) {
    if (car.status !== 'gravel') continue;
    const normDir = ((car.gravelDir ?? 0) % 6 + 6) % 6;
    const key = car.gravelHex
      ? `hex:${cellKey(car.gravelHex.q, car.gravelHex.r)}`
      : `wall:${cellKey(car.q, car.r)}:${normDir}`;
    const list = groups.get(key);
    if (list) list.push(car);
    else groups.set(key, [car]);
  }
  const offsets = new Map<string, Point2D>();
  for (const members of groups.values()) {
    if (members.length < 2) continue;
    const sorted = [...members].sort((a, b) => a.id.localeCompare(b.id));
    if (sorted.length === 2) {
      const perpRad = ((dirAngleDeg(sorted[0].gravelDir ?? 0, ori) + 90) * Math.PI) / 180;
      const dx = Math.cos(perpRad) * 7;
      const dy = Math.sin(perpRad) * 7;
      offsets.set(sorted[0].id, { x: -dx, y: -dy });
      offsets.set(sorted[1].id, { x: dx, y: dy });
    } else {
      for (let i = 0; i < sorted.length; i++) {
        const angle = (2 * Math.PI * i) / sorted.length;
        offsets.set(sorted[i].id, {
          x: Math.cos(angle) * 7.5,
          y: Math.sin(angle) * 7.5,
        });
      }
    }
  }
  return offsets;
}

function getCarVisualPos(
  car: BoardCarRender,
  ori: TrackDefinition['orientation'],
  offset: Point2D = ZERO_OFFSET,
): Point2D {
  if (car.status !== 'gravel') return hexToPixel(car.q, car.r, ori, HEX_R);
  const axial = gravelRestAxialCoord({ q: car.q, r: car.r }, car.gravelHex, car.gravelDir);
  const px = hexToPixel(axial.q, axial.r, ori, HEX_R);
  return {
    x: px.x + offset.x,
    y: px.y + offset.y,
  };
}

export function CarChassisSvg({
  equipe,
  showShadow = true,
  showOutline = true,
}: {
  equipe: EquipeSpec;
  showShadow?: boolean;
  showOutline?: boolean;
}) {
  const colorHex = equipe.hex;
  /** Nose tip uses the Equipe contrast color, so light bodies (Branco) get a dark tip. */
  const noseTip = equipe.text;
  return (
    <>
      {showShadow && <ellipse cx={0} cy={2} rx={14} ry={8.5} fill="rgba(0,0,0,0.45)" />}
      {showOutline && (
        <g
          data-car-outline="contrast"
          fill={CAR_CONTRAST_OUTLINE}
          stroke={CAR_CONTRAST_OUTLINE}
          strokeWidth={3}
          strokeLinejoin="round"
        >
          <rect x={-14.5} y={-6.8} width={3.2} height={13.6} rx={1} />
          <path d={CAR_BODY_PATH} />
          <path d={CAR_FRONT_WING_PATH} />
        </g>
      )}
      <rect x={-12} y={-8.5} width={6.5} height={3.2} rx={1.2} fill="#0f172a" stroke="#475569" strokeWidth={0.6} />
      <rect x={-12} y={5.3} width={6.5} height={3.2} rx={1.2} fill="#0f172a" stroke="#475569" strokeWidth={0.6} />
      <rect x={4} y={-8.2} width={5.8} height={2.8} rx={1.1} fill="#0f172a" stroke="#475569" strokeWidth={0.6} />
      <rect x={4} y={5.4} width={5.8} height={2.8} rx={1.1} fill="#0f172a" stroke="#475569" strokeWidth={0.6} />
      <rect x={-14.5} y={-6.8} width={3.2} height={13.6} rx={1} fill={colorHex} stroke={CAR_EDGE} strokeWidth={0.8} />
      <path d={CAR_BODY_PATH} fill={colorHex} stroke={CAR_EDGE} strokeWidth={0.9} strokeLinejoin="round" />
      <path d={CAR_FRONT_WING_PATH} fill={colorHex} stroke={CAR_EDGE} strokeWidth={0.8} />
      <polygon data-car-nose points="11.8,-1.8 15.2,0 11.8,1.8" fill={noseTip} opacity={0.95} />
    </>
  );
}

export function TrackBoardSvg({
  track,
  cars = [],
  activeWeatherPoint = null,
  weather = 'sun',
  intentPreview = null,
  className = 'h-full w-full block',
}: TrackBoardSvgProps) {
  const ori = track.orientation;
  const rotDeg = track.visual?.displayRotationDeg ?? 0;
  const counterRot = rotDeg === 0 ? 0 : -rotDeg;
  const pal = track.visual?.palette;

  const theme = {
    bg: pal?.background || GROW_DEFAULTS.background,
    gravelOuter: GROW_DEFAULTS.gravelOuter,
    gravelFill: pal?.gravel || GROW_DEFAULTS.gravelFill,
    asphaltFill: pal?.asphalt || GROW_DEFAULTS.asphaltFill,
    asphaltStroke: GROW_DEFAULTS.asphaltStroke,
    pitFill: pal?.pit || GROW_DEFAULTS.pitFill,
    pitStroke: GROW_DEFAULTS.pitStroke,
    barrierA: GROW_DEFAULTS.barrierA,
    barrierB: GROW_DEFAULTS.barrierB,
    labelFill: GROW_DEFAULTS.labelFill,
    wpBadgeBg: GROW_DEFAULTS.wpBadgeBg,
  };

  const geometry = useMemo(() => {
    const viewBox = computeViewBox(track, rotDeg, HEX_R);
    const cellMap = new Map(track.cells.map((c) => [cellKey(c.q, c.r), c]));
    const gridMap = new Map<string, TrackGridSlot>(track.grid.map((g) => [cellKey(g.q, g.r), g]));
    const wpByCell = new Map<string, number>();
    for (const wp of track.weatherPoints) {
      for (const h of wp.hexes) {
        wpByCell.set(cellKey(h.q, h.r), wp.number);
      }
    }

    const cellGeoms = track.cells.map((cell) => {
      const k = cellKey(cell.q, cell.r);
      const center = hexToPixel(cell.q, cell.r, ori, HEX_R);
      const gravelPts = polygonPoints(hexCorners(center.x, center.y, ori, HEX_R + 0.5));
      const cellPts = polygonPoints(hexCorners(center.x, center.y, ori, HEX_R - 0.35));
      return {
        key: k,
        cell,
        center,
        gravelPts,
        cellPts,
        wpNum: wpByCell.get(k) ?? null,
        gridSlot: gridMap.get(k) ?? null,
      };
    });

    const pitGeoms = cellGeoms.filter((cg) => cg.cell.surface === 'pit');
    const pitCentroid =
      pitGeoms.length > 0
        ? pitGeoms.reduce(
            (acc, cg) => ({
              x: acc.x + cg.center.x / pitGeoms.length,
              y: acc.y + cg.center.y / pitGeoms.length,
            }),
            { x: 0, y: 0 },
          )
        : null;

    const finishGeoms = track.finishEdges
      .map((fe, idx) => {
        const edge = sharedEdge(fe.from, fe.to, ori, HEX_R);
        if (!edge) return null;
        const isPit = cellMap.get(cellKey(fe.from.q, fe.from.r))?.surface === 'pit';
        const dx = edge.p2.x - edge.p1.x;
        const dy = edge.p2.y - edge.p1.y;
        const len = Math.hypot(dx, dy);
        const angleDeg = (Math.atan2(dy, dx) * 180) / Math.PI;
        return { key: `fe-${idx}`, edge, isPit, len, angleDeg };
      })
      .filter((x): x is NonNullable<typeof x> => x !== null);

    const barrierGeoms = track.barriers
      .map((b, idx) => {
        const edge = sharedEdge(b.a, b.b, ori, HEX_R);
        if (!edge) return null;
        return { key: `bar-${idx}`, edge };
      })
      .filter((x): x is NonNullable<typeof x> => x !== null);

    const wpBadgeGeoms = track.weatherPoints.map((wp) => {
      const hint = track.visual?.weatherPointBadges?.find((b) => b.number === wp.number);
      const anchor = hint ? hint.badgePos : wp.hexes[0];
      const pos = hexToPixel(anchor.q, anchor.r, ori, HEX_R);
      return { number: wp.number, pos };
    });

    const labelGeoms = (track.visual?.labels ?? []).map((lb, idx) => ({
      key: `lbl-${idx}`,
      text: lb.text,
      pos: hexToPixel(lb.pos.q, lb.pos.r, ori, HEX_R),
    }));

    return {
      viewBox,
      cellMap,
      cellGeoms,
      pitCentroid,
      finishGeoms,
      barrierGeoms,
      wpBadgeGeoms,
      labelGeoms,
    };
  }, [ori, rotDeg, track]);

  const { viewBox } = geometry;
  const visibleCars = cars.filter((c) => c.status !== 'abandoned');
  const gravelOffsets = computeGravelOffsets(visibleCars, ori);
  const gravelVirtualHexes = (() => {
    const seen = new Map<string, HexCoord>();
    for (const car of visibleCars) {
      if (car.status !== 'gravel' || !car.gravelHex) continue;
      const k = cellKey(car.gravelHex.q, car.gravelHex.r);
      if (!seen.has(k)) seen.set(k, car.gravelHex);
    }
    return [...seen.entries()].map(([key, gh]) => {
      const center = hexToPixel(gh.q, gh.r, ori, HEX_R);
      return {
        key,
        center,
        pts: polygonPoints(hexCorners(center.x, center.y, ori, HEX_R - 0.6)),
      };
    });
  })();

  const previewGeom = (() => {
    if (!intentPreview || intentPreview.path.length === 0) return null;
    const previewCar = intentPreview.carId
      ? visibleCars.find((c) => c.id === intentPreview.carId) ?? null
      : visibleCars.find((c) => c.isActiveTurn) ?? null;
    const toneColor = INTENT_TONE_COLORS[intentPreview.tone];
    const colorSpec = getEquipe(intentPreview.carColor);
    const startPx = previewCar
      ? getCarVisualPos(previewCar, ori, gravelOffsets.get(previewCar.id))
      : hexToPixel(intentPreview.from.q, intentPreview.from.r, ori, HEX_R);
    const rawCoords = [startPx];
    const stepHexes = intentPreview.path.map((h, i) => {
      const hp = hexToPixel(h.q, h.r, ori, HEX_R);
      rawCoords.push(hp);
      const isLast = i === intentPreview.path.length - 1;
      const pts = polygonPoints(hexCorners(hp.x, hp.y, ori, HEX_R - 1.5));
      return { key: `int-${i}`, pts, isLast };
    });
    let endPx = rawCoords[rawCoords.length - 1];
    if (intentPreview.gravelExitTo) {
      const lastPathHex = intentPreview.path[intentPreview.path.length - 1];
      const gravelAxial = gravelExitPreviewAxialCoord(
        lastPathHex,
        intentPreview.gravelExitTo,
        (q, r) => geometry.cellMap.has(cellKey(q, r)),
      );
      endPx = hexToPixel(gravelAxial.q, gravelAxial.r, ori, HEX_R);
      rawCoords.push(endPx);
    }
    const trailCoords: Array<{ x: number; y: number }> = [];
    for (const pt of rawCoords) {
      const prev = trailCoords[trailCoords.length - 1];
      if (!prev || Math.hypot(pt.x - prev.x, pt.y - prev.y) > 0.5) {
        trailCoords.push(pt);
      }
    }
    const linePts = trailCoords.map((p) => `${p.x.toFixed(1)},${p.y.toFixed(1)}`).join(' ');
    const arrow = (() => {
      if (trailCoords.length < 2) return null;
      const prev = trailCoords[trailCoords.length - 2];
      const end = trailCoords[trailCoords.length - 1];
      const dx = end.x - prev.x;
      const dy = end.y - prev.y;
      const segLen = Math.hypot(dx, dy);
      if (segLen <= 1) return null;
      const backDist = Math.min(segLen * 0.5, 16);
      const ux = dx / segLen;
      const uy = dy / segLen;
      return {
        x: end.x - ux * backDist,
        y: end.y - uy * backDist,
        angleDeg: (Math.atan2(dy, dx) * 180) / Math.PI,
      };
    })();
    const hasVisualDisplacement = Math.hypot(endPx.x - startPx.x, endPx.y - startPx.y) > 1;
    const destAng = dirAngleDeg(intentPreview.direction, ori);
    return {
      previewCarId: previewCar?.id ?? null,
      originMode: hasVisualDisplacement ? ('dimmed' as const) : ('hidden' as const),
      toneColor,
      colorSpec,
      stepHexes,
      endPx,
      linePts,
      arrow: hasVisualDisplacement ? arrow : null,
      destAng,
      label: intentPreview.label,
    };
  })();

  return (
    <svg
      role="img"
      aria-label={`Tabuleiro da Pista ${track.name}`}
      data-track-id={track.id}
      data-orientation={track.orientation}
      viewBox={`${viewBox.minX.toFixed(1)} ${viewBox.minY.toFixed(1)} ${viewBox.width.toFixed(1)} ${viewBox.height.toFixed(1)}`}
      preserveAspectRatio="xMidYMid meet"
      className={className}
    >
      <defs>
        <pattern id="growPinstripe" width={8} height={8} patternUnits="userSpaceOnUse">
          <rect width={8} height={8} fill={theme.bg} />
          <line x1={0} y1={0} x2={0} y2={8} stroke="rgba(56,189,248,0.09)" strokeWidth={1.5} />
        </pattern>
        <pattern
          id="rainStreaks"
          width={24}
          height={24}
          patternUnits="userSpaceOnUse"
          patternTransform="rotate(25)"
        >
          <line
            x1={4}
            y1={0}
            x2={4}
            y2={10}
            stroke="rgba(125,211,252,0.16)"
            strokeWidth={1.2}
            strokeLinecap="round"
          />
          <line
            x1={16}
            y1={10}
            x2={16}
            y2={20}
            stroke="rgba(125,211,252,0.12)"
            strokeWidth={1.2}
            strokeLinecap="round"
          />
        </pattern>
      </defs>

      {/* Striped Grow navy table background */}
      <rect
        x={viewBox.minX}
        y={viewBox.minY}
        width={viewBox.width}
        height={viewBox.height}
        fill="url(#growPinstripe)"
      />

      <g data-layer="track-rotation" transform={`rotate(${rotDeg})`}>
        {/* Implicit Brita (Gravel) outer border + organic fill — zero hex grid on Brita */}
        <g
          data-layer="gravel-outer"
          fill={theme.gravelOuter}
          stroke={theme.gravelOuter}
          strokeWidth={76}
          strokeLinejoin="round"
        >
          {geometry.cellGeoms.map((cg) => (
            <polygon key={`go-${cg.key}`} points={cg.gravelPts} />
          ))}
        </g>
        <g
          data-layer="gravel-fill"
          fill={theme.gravelFill}
          stroke={theme.gravelFill}
          strokeWidth={68}
          strokeLinejoin="round"
        >
          {geometry.cellGeoms.map((cg) => (
            <polygon key={`gf-${cg.key}`} points={cg.gravelPts} />
          ))}
        </g>

        {/* Playable Casas (track & pit), weather point mini-emblems, oil slicks, and grid 1..6 */}
        <g data-layer="cells">
          {geometry.cellGeoms.map((cg) => {
            const isPit = cg.cell.surface === 'pit';
            const isActiveWp = cg.wpNum !== null && cg.wpNum === activeWeatherPoint;
            let fill = isPit ? theme.pitFill : theme.asphaltFill;
            let special = 'none';
            if (cg.wpNum !== null && !isPit) {
              special = 'weather';
              if (!pal?.asphalt) {
                fill = isActiveWp ? '#a69653' : '#9c9271';
              }
            }
            if (cg.gridSlot) {
              special = 'grid';
              if (!pal?.asphalt) {
                fill = '#4b5563';
              }
            }

            return (
              <g key={cg.key}>
                <polygon
                  data-cell={cg.key}
                  data-surface={cg.cell.surface}
                  data-special={special}
                  points={cg.cellPts}
                  fill={fill}
                  stroke={isPit ? theme.pitStroke : theme.asphaltStroke}
                  strokeWidth={1.15}
                />

                {cg.wpNum !== null && (
                  <g
                    transform={`translate(${cg.center.x.toFixed(1)},${cg.center.y.toFixed(1)}) rotate(${counterRot})`}
                  >
                    <circle
                      cx={4.5}
                      cy={3}
                      r={4.8}
                      fill="#facc15"
                      opacity={isActiveWp ? 1 : 0.85}
                    />
                    <path
                      d="M-7,3.5 a4,4 0 0,1 1.5,-7.6 a5,5 0 0,1 9.2,1.2 a3.5,3.5 0 0,1 0.3,6.4 Z"
                      fill="#f8fafc"
                      stroke="#334155"
                      strokeWidth={0.8}
                    />
                    {isActiveWp && (
                      <circle
                        cx={0}
                        cy={0}
                        r={HEX_R * 0.78}
                        fill="none"
                        stroke="#38bdf8"
                        strokeWidth={2}
                        strokeDasharray="4 3"
                        opacity={0.95}
                      />
                    )}
                  </g>
                )}

                {cg.cell.oil && (
                  <g
                    data-oil="true"
                    transform={`translate(${cg.center.x.toFixed(1)},${cg.center.y.toFixed(1)})`}
                  >
                    <path
                      d="M-7,-2 C-10,-8 -1,-11 4,-7 C11,-9 12,1 7,5 C9,10 -1,11 -5,7 C-11,8 -10,1 -7,-2 Z"
                      fill="#090b10"
                      stroke="#334155"
                      strokeWidth={1}
                    />
                    <ellipse
                      cx={-2}
                      cy={-3}
                      rx={3.4}
                      ry={1.8}
                      fill="#38bdf8"
                      opacity={0.32}
                      transform="rotate(-22)"
                    />
                    <circle cx={4} cy={3} r={1.4} fill="#a855f7" opacity={0.45} />
                  </g>
                )}

                {cg.gridSlot && (
                  <g transform={`translate(${cg.center.x.toFixed(1)},${cg.center.y.toFixed(1)})`}>
                    <g transform={`rotate(${dirAngleDeg(cg.gridSlot.direction, ori)})`}>
                      <path
                        d="M 3,-9 L 11,-9 L 11,9 L 3,9"
                        fill="none"
                        stroke="#facc15"
                        strokeWidth={2.2}
                        strokeLinecap="round"
                      />
                    </g>
                    <g data-grid-label={cg.gridSlot.position} transform={`rotate(${counterRot})`}>
                      <text
                        x={0}
                        y={4.5}
                        textAnchor="middle"
                        fontSize={12}
                        fontWeight={900}
                        fill="#fef08a"
                        stroke="#0f172a"
                        strokeWidth={2.5}
                        paintOrder="stroke"
                      >
                        {cg.gridSlot.position}
                      </text>
                    </g>
                  </g>
                )}
              </g>
            );
          })}
        </g>

        {/* BOXES upright label */}
        {geometry.pitCentroid && (
          <g
            data-boxes-label="true"
            transform={`translate(${geometry.pitCentroid.x.toFixed(1)},${geometry.pitCentroid.y.toFixed(1)}) rotate(${counterRot})`}
          >
            <rect
              x={-26}
              y={-8}
              width={52}
              height={16}
              rx={4}
              fill="rgba(15,23,42,0.72)"
              stroke="rgba(251,191,36,0.55)"
              strokeWidth={1}
            />
            <text
              x={0}
              y={3.5}
              textAnchor="middle"
              fontSize={9.5}
              fontWeight={900}
              letterSpacing={1.2}
              fill="#fde68a"
            >
              BOXES
            </text>
          </g>
        )}

        {/* Linha de Chegada (checkered on asphalt, dashed white in Boxes) */}
        <g data-layer="finish-edges">
          {geometry.finishGeoms.map((fg) => {
            if (fg.isPit) {
              return (
                <line
                  key={fg.key}
                  data-finish-kind="pit"
                  x1={fg.edge.p1.x.toFixed(1)}
                  y1={fg.edge.p1.y.toFixed(1)}
                  x2={fg.edge.p2.x.toFixed(1)}
                  y2={fg.edge.p2.y.toFixed(1)}
                  stroke="#f8fafc"
                  strokeWidth={3}
                  strokeDasharray="4 3"
                  opacity={0.85}
                />
              );
            }
            const nSq = 4;
            const sq = fg.len / nSq;
            return (
              <g
                key={fg.key}
                data-finish-kind="asphalt"
                transform={`translate(${fg.edge.p1.x.toFixed(1)},${fg.edge.p1.y.toFixed(1)}) rotate(${fg.angleDeg.toFixed(1)})`}
              >
                {Array.from({ length: nSq }, (_, i) => (
                  <g key={i}>
                    <rect
                      x={(i * sq).toFixed(1)}
                      y={-3.2}
                      width={sq.toFixed(1)}
                      height={3.2}
                      fill={i % 2 === 0 ? '#ffffff' : '#0f172a'}
                    />
                    <rect
                      x={(i * sq).toFixed(1)}
                      y={0}
                      width={sq.toFixed(1)}
                      height={3.2}
                      fill={i % 2 === 0 ? '#0f172a' : '#ffffff'}
                    />
                  </g>
                ))}
              </g>
            );
          })}
        </g>

        {/* Muros (zebra barriers on exact shared hex edges) */}
        <g data-layer="barriers">
          {geometry.barrierGeoms.map((bg) => (
            <g key={bg.key} data-barrier={bg.key}>
              <line
                x1={bg.edge.p1.x.toFixed(1)}
                y1={bg.edge.p1.y.toFixed(1)}
                x2={bg.edge.p2.x.toFixed(1)}
                y2={bg.edge.p2.y.toFixed(1)}
                stroke={theme.barrierA}
                strokeWidth={6.5}
                strokeLinecap="round"
              />
              <line
                x1={bg.edge.p1.x.toFixed(1)}
                y1={bg.edge.p1.y.toFixed(1)}
                x2={bg.edge.p2.x.toFixed(1)}
                y2={bg.edge.p2.y.toFixed(1)}
                stroke={theme.barrierB}
                strokeWidth={3}
                strokeDasharray="5 5"
                strokeLinecap="butt"
              />
            </g>
          ))}
        </g>

        {/* Prévia de Jogada — destaques das Casas sob a camada dos carros */}
        {previewGeom && (
          <g data-layer="intent-preview-cells">
            {previewGeom.stepHexes.map((sh) => (
              <polygon
                key={sh.key}
                points={sh.pts}
                fill={previewGeom.toneColor}
                fillOpacity={sh.isLast ? 0.38 : 0.2}
                stroke={previewGeom.toneColor}
                strokeWidth={sh.isLast ? 2.6 : 1.6}
              />
            ))}
          </g>
        )}

        {/* Weather Point Badges (1..6, counter-rotated upright) */}
        <g data-layer="weather-badges">
          {geometry.wpBadgeGeoms.map((wp) => {
            const isActive = wp.number === activeWeatherPoint;
            return (
              <g
                key={`wpb-${wp.number}`}
                data-wp-badge={wp.number}
                data-active={isActive ? 'true' : 'false'}
                transform={`translate(${wp.pos.x.toFixed(1)},${wp.pos.y.toFixed(1)}) rotate(${counterRot})`}
              >
                {isActive && (
                  <circle
                    cx={0}
                    cy={0}
                    r={18}
                    fill="none"
                    stroke="#38bdf8"
                    strokeWidth={2.5}
                    className="svg-pulse"
                  />
                )}
                <circle
                  cx={0}
                  cy={0}
                  r={isActive ? 13 : 11}
                  fill={isActive ? '#0284c7' : theme.wpBadgeBg}
                  stroke="#ffffff"
                  strokeWidth={2.2}
                />
                <text x={0} y={4.5} textAnchor="middle" fontSize={12.5} fontWeight={900} fill="#ffffff">
                  {wp.number}
                </text>
              </g>
            );
          })}
        </g>

        {/* Virtual Brita hex outlines for external gravel cars */}
        {gravelVirtualHexes.length > 0 && (
          <g data-layer="gravel-virtual-hexes">
            {gravelVirtualHexes.map((vh) => (
              <g key={vh.key} data-gravel-hex={vh.key}>
                <polygon
                  points={vh.pts}
                  fill="rgba(217,119,6,0.16)"
                  stroke="#f87171"
                  strokeWidth={1.6}
                  strokeDasharray="4 3"
                  strokeOpacity={0.78}
                />
                <g
                  transform={`translate(${vh.center.x.toFixed(1)},${vh.center.y.toFixed(1)}) rotate(${counterRot}) translate(0,20)`}
                >
                  <rect
                    x={-19}
                    y={-8}
                    width={38}
                    height={14}
                    rx={4}
                    fill="#0f172a"
                    stroke="#ef4444"
                    strokeWidth={1.5}
                  />
                  <text
                    x={0}
                    y={2.5}
                    textAnchor="middle"
                    fontSize={8.5}
                    fontWeight={900}
                    fill="#ef4444"
                  >
                    BRITA
                  </text>
                </g>
              </g>
            ))}
          </g>
        )}

        {/* Vector F-1 Cars */}
        <g data-layer="cars">
          {visibleCars.map((car) => {
            const spec = getEquipe(car.color);
            const pos = getCarVisualPos(car, ori, gravelOffsets.get(car.id));
            const ang = dirAngleDeg(car.direction, ori);
            const visualAng = car.status === 'oil_spin' ? ang + 38 : ang;

            const specialTag =
              car.status === 'oil_spin'
                ? { text: 'ÓLEO', color: '#f59e0b' }
                : car.status === 'gravel' && !car.gravelHex
                  ? { text: 'BRITA', color: '#ef4444' }
                  : car.status === 'pit'
                    ? { text: 'BOX', color: '#c084fc' }
                    : null;

            const isPreviewCar = previewGeom?.previewCarId === car.id;
            if (isPreviewCar && previewGeom?.originMode === 'hidden') {
              return null;
            }
            const isDimmedOrigin = isPreviewCar && previewGeom?.originMode === 'dimmed';

            return (
              <g
                key={car.id}
                data-car-id={car.id}
                data-car-status={car.status}
                data-car-preview-origin={isDimmedOrigin ? 'dimmed' : undefined}
                opacity={isDimmedOrigin ? 0.18 : undefined}
                transform={`translate(${pos.x.toFixed(1)},${pos.y.toFixed(1)})`}
              >
                {!isDimmedOrigin && car.isActiveTurn && (
                  <circle
                    cx={0}
                    cy={0}
                    r={HEX_R * 1.18}
                    fill="none"
                    stroke="#facc15"
                    strokeWidth={3}
                    className="svg-pulse"
                  />
                )}
                {!isDimmedOrigin && car.status === 'oil_spin' && (
                  <>
                    <path
                      d="M-15,-8 A17,17 0 0,1 14,-9"
                      fill="none"
                      stroke="#fbbf24"
                      strokeWidth={2.4}
                      strokeDasharray="4 3"
                    />
                    <path
                      d="M15,8 A17,17 0 0,1 -14,9"
                      fill="none"
                      stroke="#fbbf24"
                      strokeWidth={2.4}
                      strokeDasharray="4 3"
                    />
                  </>
                )}
                {!isDimmedOrigin && car.status === 'gravel' && !car.gravelHex && (
                  <circle
                    cx={0}
                    cy={0}
                    r={15}
                    fill="rgba(217,119,6,0.28)"
                    stroke="#f87171"
                    strokeWidth={2}
                    strokeDasharray="3 3"
                  />
                )}

                <g transform={`rotate(${visualAng})`}>
                  <CarChassisSvg equipe={spec} showShadow={!isDimmedOrigin} showOutline={!isDimmedOrigin} />
                </g>

                {!isDimmedOrigin && (
                  <g data-car-badge="true" transform={`rotate(${counterRot})`}>
                    <circle cx={0} cy={0} r={5.6} fill="#0f172a" opacity={0.82} />
                    <text x={0} y={3} textAnchor="middle" fontSize={8.2} fontWeight={900} fill="#ffffff">
                      {car.position}
                    </text>
                  </g>
                )}

                {!isDimmedOrigin && (specialTag ? (
                  <g transform={`rotate(${counterRot}) translate(0,20)`}>
                    <rect
                      x={-19}
                      y={-8}
                      width={38}
                      height={14}
                      rx={4}
                      fill="#0f172a"
                      stroke={specialTag.color}
                      strokeWidth={1.5}
                    />
                    <text
                      x={0}
                      y={2.5}
                      textAnchor="middle"
                      fontSize={8.5}
                      fontWeight={900}
                      fill={specialTag.color}
                    >
                      {specialTag.text}
                    </text>
                  </g>
                ) : car.isActiveTurn && car.status !== 'gravel' ? (
                  <g transform={`rotate(${counterRot}) translate(0,22)`}>
                    <rect
                      x={-28}
                      y={-8}
                      width={56}
                      height={15}
                      rx={4}
                      fill="#facc15"
                      stroke="#0f172a"
                      strokeWidth={1.4}
                    />
                    <text x={0} y={3} textAnchor="middle" fontSize={9} fontWeight={900} fill="#0f172a">
                      {car.name.slice(0, 6)} · {car.gear === 0 ? 'PM' : `${car.gear}ª`}
                    </text>
                  </g>
                ) : null)}
              </g>
            );
          })}
        </g>

        {/* Corner Labels (counter-rotated upright) */}
        <g data-layer="corner-labels">
          {geometry.labelGeoms.map((lb) => (
            <g
              key={lb.key}
              data-corner-label={lb.text}
              transform={`translate(${lb.pos.x.toFixed(1)},${lb.pos.y.toFixed(1)}) rotate(${counterRot})`}
            >
              <text
                x={0}
                y={0}
                textAnchor="middle"
                fontSize={10.5}
                fontWeight={800}
                letterSpacing={0.9}
                fill={theme.labelFill}
                stroke="rgba(2,6,23,0.9)"
                strokeWidth={3.5}
                paintOrder="stroke"
              >
                {lb.text}
              </text>
            </g>
          ))}
        </g>

        {/* Prévia de Jogada — primeiro plano acima dos carros */}
        {previewGeom && (
          <g data-layer="intent-preview">
            {previewGeom.arrow && (
              <>
                <polyline
                  points={previewGeom.linePts}
                  fill="none"
                  stroke={previewGeom.toneColor}
                  strokeWidth={3.6}
                  strokeDasharray="8 6"
                  strokeLinecap="round"
                  className="svg-march"
                />
                <g
                  transform={`translate(${previewGeom.arrow.x.toFixed(1)},${previewGeom.arrow.y.toFixed(1)}) rotate(${previewGeom.arrow.angleDeg.toFixed(1)})`}
                >
                  <polygon
                    data-intent-arrow="true"
                    points="5.5,0 -4,-4.8 -2,0 -4,4.8"
                    fill={previewGeom.toneColor}
                    stroke="#0f172a"
                    strokeWidth={0.9}
                    strokeLinejoin="round"
                  />
                </g>
              </>
            )}
            <circle
              data-intent-ring="true"
              cx={previewGeom.endPx.x.toFixed(1)}
              cy={previewGeom.endPx.y.toFixed(1)}
              r={HEX_R * 1.18}
              fill="none"
              stroke={previewGeom.toneColor}
              strokeWidth={2.8}
              strokeDasharray="6 4"
              className="svg-pulse"
            />
            <g
              data-intent-destination="true"
              transform={`translate(${previewGeom.endPx.x.toFixed(1)},${previewGeom.endPx.y.toFixed(1)}) rotate(${previewGeom.destAng})`}
              opacity={0.95}
            >
              <CarChassisSvg equipe={previewGeom.colorSpec} showShadow={false} />
            </g>
            <g
              data-intent-pill="true"
              transform={`translate(${previewGeom.endPx.x.toFixed(1)},${previewGeom.endPx.y.toFixed(1)}) rotate(${counterRot}) translate(0,-24)`}
            >
              <rect
                x={-48}
                y={-11}
                width={96}
                height={20}
                rx={6}
                fill="#0f172a"
                stroke={previewGeom.toneColor}
                strokeWidth={2}
              />
              <text
                x={0}
                y={3}
                textAnchor="middle"
                fontSize={10.5}
                fontWeight={900}
                fill={previewGeom.toneColor}
              >
                {previewGeom.label}
              </text>
            </g>
          </g>
        )}
      </g>

      {/* Subtle rain streaks overlay when raining */}
      {weather === 'rain' && (
        <rect
          data-layer="rain-overlay"
          x={viewBox.minX}
          y={viewBox.minY}
          width={viewBox.width}
          height={viewBox.height}
          fill="url(#rainStreaks)"
          pointerEvents="none"
        />
      )}
    </svg>
  );
}

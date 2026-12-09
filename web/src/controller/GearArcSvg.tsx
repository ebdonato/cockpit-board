import { getCarColorSpec } from '../shared/colors';
import type { CarColor } from '../shared/protocol';
import { formatGear, formatSpeed } from '../shared/raceMeta';

export interface GearArcSvgProps {
  currentGear: number;
  selectedGear: number | null;
  legalGears: number[];
  vl: number;
  limiterGear: number | null;
  carColor: CarColor;
  canBrake: boolean;
  useBrake: boolean;
  onSelectGear: (gear: number) => void;
  onToggleBrake: () => void;
}

const CX = 128;
const CY = 104;
const RADIUS = 82;

function nodePosition(gear: number): { x: number; y: number } {
  // Gear 0 (PM) at 180 deg (left) -> Gear 6 (6ª) at 0 deg (right)
  const angleDeg = 180 - gear * 30;
  const rad = (angleDeg * Math.PI) / 180;
  return {
    x: CX + RADIUS * Math.cos(rad),
    y: CY - RADIUS * Math.sin(rad),
  };
}

export function GearArcSvg({
  currentGear,
  selectedGear,
  legalGears,
  vl,
  limiterGear,
  carColor,
  canBrake,
  useBrake,
  onSelectGear,
  onToggleBrake,
}: GearArcSvgProps) {
  const legalSet = new Set(legalGears);
  const carHex = getCarColorSpec(carColor).hex;
  const displayGear = selectedGear ?? currentGear;

  return (
    <div className="flex items-center gap-2 rounded-xl border border-white/15 bg-[#091529]/75 px-2.5 py-2">
      <svg
        data-gear-arc="true"
        role="group"
        aria-label="Câmbio em arco de marchas"
        viewBox="0 0 256 126"
        className="h-[112px] min-w-0 flex-1 select-none"
      >
        {/* Background semi-circular track */}
        <path
          d={`M ${CX - RADIUS} ${CY} A ${RADIUS} ${RADIUS} 0 0 1 ${CX + RADIUS} ${CY}`}
          fill="none"
          stroke="rgba(255,255,255,0.16)"
          strokeWidth={26}
          strokeLinecap="round"
        />

        {/* Gear nodes 0 (PM) to 6 (6ª) */}
        {[0, 1, 2, 3, 4, 5, 6].map((g) => {
          const { x, y } = nodePosition(g);
          const isLegal = legalSet.has(g);
          const isSelected = selectedGear === g;
          const isCurrent = currentGear === g;
          const isLimiter = limiterGear === g;

          let fill = '#e2e8f0';
          let textFill = '#0f172a';
          if (g >= 5) {
            fill = '#ea580c';
            textFill = '#ffffff';
          } else if (g >= 1) {
            fill = '#eab308';
            textFill = '#0f172a';
          }
          if (isSelected) {
            fill = '#2563eb';
            textFill = '#ffffff';
          }

          return (
            <g
              key={g}
              data-gear-node={g}
              data-legal={isLegal ? 'true' : 'false'}
              role="button"
              tabIndex={isLegal ? 0 : -1}
              aria-label={`Marcha ${formatGear(g)} (${formatSpeed(g)} km/h)`}
              aria-disabled={!isLegal}
              aria-pressed={isSelected}
              onClick={() => {
                if (isLegal) onSelectGear(g);
              }}
              onKeyDown={(e) => {
                if (isLegal && (e.key === 'Enter' || e.key === ' ')) {
                  e.preventDefault();
                  onSelectGear(g);
                }
              }}
              opacity={isLegal ? 1 : 0.45}
              style={{ cursor: isLegal ? 'pointer' : 'not-allowed' }}
            >
              <circle
                cx={x}
                cy={y}
                r={isSelected ? 19 : 16}
                fill={fill}
                stroke={isSelected ? '#ffffff' : '#0f172a'}
                strokeWidth={isSelected ? 3 : 1.5}
              />
              <text
                x={x}
                y={y + 4}
                textAnchor="middle"
                fontSize={11}
                fontWeight={900}
                fill={textFill}
              >
                {formatGear(g)}
              </text>

              {/* Current gear indicator pin */}
              {isCurrent && (
                <circle
                  data-current-gear-pin={g}
                  cx={x - 11}
                  cy={y - 11}
                  r={5}
                  fill={carHex}
                  stroke="#ffffff"
                  strokeWidth={1.6}
                />
              )}

              {/* Pino Limitador on VL + 1 */}
              {isLimiter && (
                <g data-limiter-pin={g}>
                  <circle
                    cx={x + 12}
                    cy={y - 12}
                    r={7.5}
                    fill="#7c2d12"
                    stroke="#fca5a5"
                    strokeWidth={1.6}
                  />
                  <text
                    x={x + 12}
                    y={y - 9.5}
                    textAnchor="middle"
                    fontSize={6.8}
                    fontWeight={900}
                    fill="#fee2e2"
                  >
                    VL
                  </text>
                </g>
              )}
            </g>
          );
        })}

        {/* Center telemetry readout */}
        <text
          x={CX}
          y={CY - 18}
          textAnchor="middle"
          fontSize={10}
          fontWeight={800}
          fill="#93c5fd"
        >
          CÂMBIO · VL {formatGear(vl)}
        </text>
        <text
          x={CX}
          y={CY + 2}
          textAnchor="middle"
          fontSize={18}
          fontWeight={900}
          fill="#ffffff"
        >
          {formatSpeed(displayGear)} km/h
        </text>
      </svg>

      {/* Brake pedal button (ready for Ticket #18 deliberate braking; disabled when unavailable) */}
      <button
        type="button"
        disabled={!canBrake}
        onClick={onToggleBrake}
        aria-pressed={useBrake}
        className={`flex h-[96px] w-[72px] shrink-0 flex-col items-center justify-center gap-1 rounded-xl border-2 px-1 text-center transition ${
          !canBrake
            ? 'cursor-not-allowed border-slate-600 bg-slate-800/50 text-slate-400 opacity-40'
            : useBrake
              ? 'border-amber-400 bg-gradient-to-b from-amber-700 to-amber-900 text-amber-100 shadow-lg'
              : 'border-slate-500 bg-gradient-to-b from-slate-700 to-slate-800 text-slate-100 hover:border-slate-300'
        }`}
      >
        <span className="text-lg" aria-hidden="true">
          🛑
        </span>
        <span className="text-[10px] font-black tracking-wide uppercase">Freio</span>
        <span className="font-mono-tabular text-[10px] font-bold">
          {!canBrake ? 'X' : useBrake ? '-1 casa' : 'Off'}
        </span>
      </button>
    </div>
  );
}

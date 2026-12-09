import type { AvailableAction } from '../shared/protocol';
import { formatAngleLabel, getOutcomeMeta } from '../shared/raceMeta';

export interface DirectionFanProps {
  actionsForGear: AvailableAction[];
  selectedActionId: string | null;
  onSelectAction: (action: AvailableAction) => void;
}

export function DirectionFan({
  actionsForGear,
  selectedActionId,
  onSelectAction,
}: DirectionFanProps) {
  // Sort left-to-right by relative steering angle (-120, -60, 0, +60, +120)
  const sorted = [...actionsForGear].sort(
    (a, b) => (a.relativeAngleDeg ?? 0) - (b.relativeAngleDeg ?? 0),
  );

  return (
    <section aria-label="Leque direcional de movimento" className="flex flex-col gap-1.5">
      <div className="flex items-center justify-between px-0.5 text-[11px] font-bold text-blue-200">
        <span>Direção relativa ao volante</span>
        <span className="text-[10px] text-blue-300/80">180° proibido</span>
      </div>
      <div
        className={`grid gap-1.5 ${
          sorted.length >= 5
            ? 'grid-cols-5'
            : sorted.length === 1
              ? 'grid-cols-1'
              : 'grid-cols-3'
        }`}
      >
        {sorted.map((act) => {
          const deg = act.relativeAngleDeg ?? 0;
          const selected = act.actionId === selectedActionId;
          const om = getOutcomeMeta(act.outcome, act.causesAbandonment);
          return (
            <button
              key={act.actionId}
              type="button"
              onClick={() => onSelectAction(act)}
              aria-pressed={selected}
              className={`flex min-h-[68px] flex-col items-center justify-center gap-1 rounded-xl border-2 px-1 py-1.5 transition ${
                selected
                  ? 'border-blue-300 bg-[#1d4ed8] shadow-md'
                  : 'border-white/15 bg-[#091529]/85 hover:border-blue-400/60'
              }`}
            >
              <svg
                viewBox="0 0 24 24"
                className="h-5 w-5"
                style={{ transform: `rotate(${deg}deg)` }}
                aria-hidden="true"
              >
                <path
                  d="M12 3 L19 13 H14.5 V21 H9.5 V13 H5 Z"
                  fill={selected ? '#ffffff' : om.color}
                />
              </svg>
              <span className="font-mono-tabular text-xs font-black text-white">
                {act.gear === 0 && act.outcome === 'boxes'
                  ? 'Parar nos Boxes (PM)'
                  : formatAngleLabel(deg)}
              </span>
              <span
                className="rounded px-1.5 py-0.5 text-[10px] leading-none font-extrabold"
                style={{
                  backgroundColor: selected ? 'rgba(15,23,42,0.55)' : 'rgba(15,23,42,0.8)',
                  color: om.color,
                }}
              >
                {om.short}
              </span>
            </button>
          );
        })}
      </div>
    </section>
  );
}

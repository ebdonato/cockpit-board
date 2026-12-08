import { getCarColorSpec } from '../shared/colors';
import type { CarColor, TireType, WearTracks } from '../shared/protocol';

export interface WearTracksBarProps {
  wear: WearTracks;
  tireType: TireType;
  carColor: CarColor;
}

interface StripProps {
  label: string;
  value: number;
  slots: Array<{ key: string; label: string; zoneClass: string; active: boolean }>;
  pegHex: string;
  compact?: boolean;
}

function GrowStrip({ label, slots, pegHex, compact = false }: StripProps) {
  return (
    <div className="flex items-stretch overflow-hidden rounded-lg border-[1.5px] border-[#091529] bg-[#e2e8f0] text-slate-900 shadow-sm">
      <div
        className={`flex shrink-0 items-center justify-center bg-[#dc2626] px-1 text-center font-black tracking-tight text-white uppercase ${
          compact ? 'w-[54px] text-[8px]' : 'w-[66px] text-[8.5px]'
        }`}
      >
        {label}
      </div>
      <div className="font-mono-tabular flex min-w-0 flex-1 items-stretch">
        {slots.map((slot, idx) => (
          <div
            key={slot.key}
            className={`relative flex min-h-[28px] min-w-0 flex-1 flex-col items-center justify-between py-0.5 text-[9px] leading-none font-bold ${
              idx > 0 ? 'border-l border-slate-400/80' : ''
            } ${slot.zoneClass}`}
          >
            <span className="truncate">{slot.label}</span>
            <span className="relative flex h-3.5 w-3.5 items-center justify-center">
              <span className="h-2 w-2 rounded-full bg-[#0f172a]" />
              {slot.active && (
                <span
                  data-peg={label}
                  className="absolute h-3.5 w-3.5 rounded-full border-2 border-white shadow"
                  style={{ backgroundColor: pegHex }}
                />
              )}
            </span>
          </div>
        ))}
      </div>
    </div>
  );
}

export function WearTracksBar({ wear, tireType, carColor }: WearTracksBarProps) {
  const pegHex = getCarColorSpec(carColor).hex;

  const suspSlots = Array.from({ length: 11 }, (_, i) => {
    let zoneClass = 'bg-[#e5e7eb] text-slate-900';
    if (i === 10) {
      zoneClass = 'bg-[#ea580c] text-white';
    } else if (i >= 8) {
      zoneClass = 'bg-[#94a3b8] text-slate-950 shadow-[inset_0_-3px_0_#a855f7]';
    } else if (i >= 5) {
      zoneClass = 'bg-[#cbd5e1] text-slate-950 shadow-[inset_0_-3px_0_#38bdf8]';
    }
    return {
      key: `susp-${i}`,
      label: String(i),
      zoneClass,
      active: wear.suspension === i,
    };
  });

  const tireSlots = [
    ...Array.from({ length: 8 }, (_, i) => {
      let zoneClass = 'bg-[#e5e7eb] text-slate-900';
      if (i === 7) {
        zoneClass = 'bg-[#ea580c] text-white';
      } else if (i === 6) {
        zoneClass = 'bg-[#cbd5e1] text-slate-950 shadow-[inset_0_-3px_0_#38bdf8]';
      }
      return {
        key: `tire-${i}`,
        label: String(i),
        zoneClass,
        active: wear.tires === i,
      };
    }),
    {
      key: 'tire-slick',
      label: 'SLK',
      zoneClass: 'bg-[#fef08a] text-slate-950 border-l-2 border-slate-600',
      active: tireType === 'slick',
    },
    {
      key: 'tire-rain',
      label: 'BIS',
      zoneClass: 'bg-[#bfdbfe] text-slate-950',
      active: tireType === 'rain',
    },
  ];

  const spoilerLabels = ['0', '1', '2', '3', '>3'];
  const spoilerSlots = spoilerLabels.map((lbl, i) => {
    let zoneClass = 'bg-[#e5e7eb] text-slate-900';
    if (i === 4) {
      zoneClass = 'bg-[#cbd5e1] text-slate-950 shadow-[inset_0_-3px_0_#38bdf8]';
    } else if (i === 3) {
      zoneClass = 'bg-[#e5e7eb] text-slate-950 shadow-[inset_0_-3px_0_#38bdf8]';
    }
    return {
      key: `sp-${i}`,
      label: lbl,
      zoneClass,
      active: Math.min(4, wear.spoiler) === i,
    };
  });

  const brakeLabels = ['0', '1', '2', '3', '>3'];
  const brakeSlots = brakeLabels.map((lbl, i) => {
    let zoneClass = 'bg-[#e5e7eb] text-slate-900';
    if (i === 4) {
      zoneClass = 'bg-[#cbd5e1] text-slate-950 shadow-[inset_0_-3px_0_#38bdf8]';
    } else if (i <= 2) {
      zoneClass = 'bg-[#e5e7eb] text-slate-900 shadow-[inset_0_-3px_0_#f472b6]';
    }
    return {
      key: `br-${i}`,
      label: lbl,
      zoneClass,
      active: Math.min(4, wear.brakes) === i,
    };
  });

  return (
    <section aria-label="Trilhas de desgaste do carro" className="flex flex-col gap-1 px-2 pt-1.5 pb-1">
      <GrowStrip label="SUSPENSÃO" value={wear.suspension} slots={suspSlots} pegHex={pegHex} />
      <GrowStrip label="PNEUS" value={wear.tires} slots={tireSlots} pegHex={pegHex} />
      <div className="grid grid-cols-2 gap-1">
        <GrowStrip
          label="SPOILER"
          value={wear.spoiler}
          slots={spoilerSlots}
          pegHex={pegHex}
          compact
        />
        <GrowStrip
          label="FREIOS"
          value={wear.brakes}
          slots={brakeSlots}
          pegHex={pegHex}
          compact
        />
      </div>
    </section>
  );
}

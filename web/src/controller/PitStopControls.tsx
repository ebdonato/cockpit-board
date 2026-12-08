import { useEffect, useMemo, useState } from 'react';
import type { AvailableAction, CarView, RepairTrack, WeatherType } from '../shared/protocol';
import {
  formatAngleLabel,
  formatDirectionShort,
  formatRepairTrackName,
  formatTireName,
  formatWearValue,
  getOutcomeMeta,
} from '../shared/raceMeta';

export interface PitStopControlsProps {
  car: CarView;
  weather: WeatherType;
  actions: AvailableAction[];
  selectedActionId: string | null;
  busy: boolean;
  pitFeedback: string | null;
  onSelectAction: (action: AvailableAction) => void;
  onRequestRelease: (action: AvailableAction) => void;
}

interface TrackRowMeta {
  track: RepairTrack;
  currentVal: number;
  statusLabel: string;
  badgeTone: 'ok' | 'fast' | 'slow' | 'nr';
  action: AvailableAction | null;
  disabled: boolean;
}

export function PitStopControls({
  car,
  weather,
  actions,
  selectedActionId,
  busy,
  pitFeedback,
  onSelectAction,
  onRequestRelease,
}: PitStopControlsProps) {
  const defaultTargetTire: 'slick' | 'rain' =
    weather === 'rain' ? 'rain' : weather === 'sun' ? 'slick' : car.tireType === 'rain' ? 'rain' : 'slick';
  const [targetTire, setTargetTire] = useState<'slick' | 'rain'>(defaultTargetTire);

  const releaseActions = useMemo(
    () => actions.filter((a) => a.type === 'pit_request_release'),
    [actions],
  );

  const [selectedReleaseId, setSelectedReleaseId] = useState<string | null>(null);

  useEffect(() => {
    if (releaseActions.length === 0) {
      setSelectedReleaseId(null);
      return;
    }
    setSelectedReleaseId((prev) => {
      if (prev && releaseActions.some((a) => a.actionId === prev)) return prev;
      const straight = releaseActions.find((a) => a.relativeAngleDeg === 0);
      return (straight ?? releaseActions[0]).actionId;
    });
  }, [releaseActions]);

  const activeReleaseAction = useMemo(
    () => releaseActions.find((a) => a.actionId === selectedReleaseId) ?? releaseActions[0] ?? null,
    [releaseActions, selectedReleaseId],
  );

  const changeTireAction = useMemo(
    () => actions.find((a) => a.type === 'pit_change_tire') ?? null,
    [actions],
  );

  const rows = useMemo<TrackRowMeta[]>(() => {
    const repairByTrack = (rt: RepairTrack): AvailableAction | null => {
      if (rt === 'tires') {
        const matchCompound = actions.find(
          (a) => a.type === 'pit_repair' && a.repairTrack === 'tires' && a.tireType === targetTire,
        );
        if (matchCompound) return matchCompound;
      }
      return actions.find((a) => a.type === 'pit_repair' && a.repairTrack === rt) ?? null;
    };

    const specs: Array<{ track: RepairTrack; val: number; isNR?: boolean }> = [
      { track: 'suspension', val: car.wear.suspension, isNR: car.wear.suspension >= 8 },
      { track: 'tires', val: car.wear.tires },
      { track: 'spoiler', val: car.wear.spoiler },
      { track: 'brakes', val: car.wear.brakes },
    ];

    return specs.map(({ track, val, isNR }) => {
      if (isNR) {
        return {
          track,
          currentVal: val,
          statusLabel: 'Não Reparável (VL-2 permanente)',
          badgeTone: 'nr',
          action: null,
          disabled: true,
        };
      }
      const act = repairByTrack(track);
      if (!act || val === 0) {
        return {
          track,
          currentVal: val,
          statusLabel: 'Intacto (desgaste 0)',
          badgeTone: 'ok',
          action: null,
          disabled: true,
        };
      }
      const targetStr = formatWearValue(track, act.repairTargetValue ?? 0);
      if (act.repairKind === 'slow') {
        return {
          track,
          currentVal: val,
          statusLabel: `Reparo Lento (1/2 → ${targetStr})`,
          badgeTone: 'slow',
          action: act,
          disabled: false,
        };
      }
      const tireNote =
        track === 'tires' ? ` + ${formatTireName(targetTire)}` : '';
      return {
        track,
        currentVal: val,
        statusLabel: `Reparo Rápido (→ 0 em 1 turno${tireNote})`,
        badgeTone: 'fast',
        action: act,
        disabled: false,
      };
    });
  }, [actions, car.wear, targetTire]);

  function handleSelectTargetTire(nextTire: 'slick' | 'rain') {
    setTargetTire(nextTire);
    // If tires fast repair is currently selected, immediately switch selection to the new compound action!
    const currentSel = actions.find((a) => a.actionId === selectedActionId);
    if (currentSel?.type === 'pit_repair' && currentSel.repairTrack === 'tires') {
      const updated = actions.find(
        (a) => a.type === 'pit_repair' && a.repairTrack === 'tires' && a.tireType === nextTire,
      );
      if (updated) {
        onSelectAction(updated);
      }
    }
  }

  return (
    <section
      aria-label="Modo Pit-Stop nos Boxes"
      className="flex flex-col gap-2 rounded-xl border-2 border-purple-400/75 bg-[#091529]/90 p-2.5 shadow-lg"
    >
      <div className="flex items-center justify-between gap-2 border-b border-purple-400/30 pb-1.5">
        <div>
          <div className="text-[10px] font-black tracking-wider text-purple-300 uppercase">
            Boxes · Ponto Morto (PM)
          </div>
          <h2 className="text-sm font-black text-white">🔧 Pit-Stop — 1 ação por turno</h2>
        </div>
        <span className="font-mono-tabular rounded bg-purple-500/25 px-2 py-0.5 text-[10px] font-black text-purple-200">
          {formatTireName(car.tireType)}
        </span>
      </div>

      {pitFeedback && (
        <div
          role="status"
          className="rounded-lg border border-amber-400/60 bg-amber-950/75 px-2.5 py-1.5 text-[11px] font-bold text-amber-100"
        >
          {pitFeedback}
        </div>
      )}

      {/* Target tire compound selector (Slick / Biscoito) */}
      <div className="flex items-center justify-between gap-2 rounded-lg border border-white/10 bg-[#0d2244]/75 px-2.5 py-1.5">
        <span className="text-[11px] font-bold text-blue-100">Pneu alvo:</span>
        <div className="flex gap-1.5" role="group" aria-label="Seletor de pneu alvo">
          <button
            type="button"
            aria-pressed={targetTire === 'slick'}
            onClick={() => handleSelectTargetTire('slick')}
            className={`rounded-lg border px-2.5 py-1 text-[11px] font-black transition ${
              targetTire === 'slick'
                ? 'border-amber-300 bg-amber-500/30 text-amber-100'
                : 'border-white/15 bg-slate-900/70 text-slate-300 hover:border-amber-400/50'
            }`}
          >
            ☀️ Slick
          </button>
          <button
            type="button"
            aria-pressed={targetTire === 'rain'}
            onClick={() => handleSelectTargetTire('rain')}
            className={`rounded-lg border px-2.5 py-1 text-[11px] font-black transition ${
              targetTire === 'rain'
                ? 'border-sky-300 bg-sky-500/30 text-sky-100'
                : 'border-white/15 bg-slate-900/70 text-slate-300 hover:border-sky-400/50'
            }`}
          >
            🌧️ Biscoito
          </button>
        </div>
      </div>

      {/* 4 Wear track repair rows */}
      <div className="flex flex-col gap-1.5">
        {rows.map((row) => {
          const isSelected = Boolean(row.action && row.action.actionId === selectedActionId);
          const trackName = formatRepairTrackName(row.track);
          const valText = formatWearValue(row.track, row.currentVal);
          return (
            <button
              key={row.track}
              type="button"
              disabled={row.disabled || busy}
              aria-pressed={isSelected}
              aria-label={
                row.badgeTone === 'nr'
                  ? `Reparar ${trackName}: Não Reparável`
                  : `Reparar ${trackName} (${row.statusLabel})`
              }
              onClick={() => {
                if (row.action) onSelectAction(row.action);
              }}
              className={`flex items-center justify-between gap-2 rounded-lg border px-2.5 py-2 text-left transition ${
                isSelected
                  ? 'border-purple-300 bg-purple-700/45 shadow-md'
                  : row.badgeTone === 'nr'
                    ? 'cursor-not-allowed border-purple-500/40 bg-slate-900/60 opacity-65'
                    : row.disabled
                      ? 'cursor-not-allowed border-white/10 bg-slate-900/40 opacity-50'
                      : 'border-white/15 bg-[#0d2244]/85 hover:border-purple-400/70'
              }`}
            >
              <div className="min-w-0">
                <div className="flex items-center gap-1.5">
                  <span className="text-xs font-black text-white">{trackName}</span>
                  <span className="font-mono-tabular rounded bg-slate-800 px-1.5 py-0.5 text-[10px] font-bold text-blue-200">
                    {valText}
                  </span>
                </div>
                <div className="text-[10px] font-semibold text-blue-200/90">{row.statusLabel}</div>
              </div>
              <span
                className={`shrink-0 rounded px-1.5 py-0.5 text-[10px] font-black uppercase ${
                  row.badgeTone === 'nr'
                    ? 'bg-purple-900/80 text-purple-200'
                    : row.badgeTone === 'slow'
                      ? 'bg-sky-500/25 text-sky-200'
                      : row.badgeTone === 'fast'
                        ? 'bg-emerald-500/25 text-emerald-200'
                        : 'bg-slate-800 text-slate-400'
                }`}
              >
                {row.badgeTone === 'nr'
                  ? 'Não Reparável'
                  : row.badgeTone === 'slow'
                    ? 'Lento 1/2'
                    : row.badgeTone === 'fast'
                      ? 'Rápido'
                      : 'OK'}
              </span>
            </button>
          );
        })}
      </div>

      {/* Isolated tire compound swap even with Tires == 0 (A-10) */}
      {changeTireAction && changeTireAction.tireType && (
        <button
          type="button"
          disabled={busy}
          aria-pressed={selectedActionId === changeTireAction.actionId}
          onClick={() => onSelectAction(changeTireAction)}
          className={`flex items-center justify-between gap-2 rounded-lg border px-2.5 py-2 text-left transition ${
            selectedActionId === changeTireAction.actionId
              ? 'border-sky-300 bg-sky-700/45 shadow-md'
              : 'border-sky-400/40 bg-[#0d2244]/80 hover:border-sky-300'
          }`}
        >
          <div>
            <div className="text-xs font-black text-white">
              🔄 Trocar pneu para {formatTireName(changeTireAction.tireType)}
            </div>
            <div className="text-[10px] font-semibold text-sky-200">
              Troca isolada de composto (mesmo com desgaste 0 · 1 turno)
            </div>
          </div>
          <span className="shrink-0 rounded bg-sky-500/25 px-1.5 py-0.5 text-[10px] font-black text-sky-200">
            A-10
          </span>
        </button>
      )}

      {/* Mechanic signal (2d6) exit controls */}
      {activeReleaseAction && (
        <div className="mt-0.5 flex flex-col gap-1.5 rounded-lg border border-purple-400/40 bg-[#120d2c]/80 p-2">
          {activeReleaseAction.pitExitBlocked ? (
            <div className="text-[11px] font-bold text-amber-300">
              🚧 Todas as saídas adjacentes estão bloqueadas (A-16) — sinal OK mantém PM sem
              colisão.
            </div>
          ) : (
            releaseActions.length > 1 && (
              <div className="flex flex-wrap items-center gap-1.5">
                <span className="text-[10px] font-bold text-purple-200">Direção de saída:</span>
                {releaseActions.map((rel) => {
                  const sel = rel.actionId === activeReleaseAction.actionId;
                  const om = getOutcomeMeta(rel.outcome, rel.causesAbandonment);
                  return (
                    <button
                      key={rel.actionId}
                      type="button"
                      aria-pressed={sel}
                      onClick={() => setSelectedReleaseId(rel.actionId)}
                      className={`rounded border px-2 py-0.5 font-mono-tabular text-[10px] font-black transition ${
                        sel
                          ? 'border-purple-300 bg-purple-600/50 text-white'
                          : 'border-white/15 bg-slate-900/70 text-slate-300'
                      }`}
                    >
                      {rel.relativeAngleDeg !== undefined
                        ? formatAngleLabel(rel.relativeAngleDeg)
                        : formatDirectionShort(rel.direction ?? 0)}{' '}
                      · {om.short}
                    </button>
                  );
                })}
              </div>
            )
          )}

          <button
            type="button"
            disabled={busy}
            onClick={() => onRequestRelease(activeReleaseAction)}
            className="w-full rounded-xl bg-purple-600 px-3 py-2.5 text-xs font-black tracking-wide text-white shadow-lg transition hover:bg-purple-500 disabled:cursor-not-allowed disabled:opacity-50"
          >
            🎲 Pedir Sinal do Mecânico (rolar 2d6)
          </button>
        </div>
      )}
    </section>
  );
}

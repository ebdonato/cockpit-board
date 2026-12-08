import { useEffect, useRef, useState } from 'react';
import type { AvailableAction } from '../shared/protocol';
import {
  formatDirectionShort,
  formatGear,
  formatRepairTrackName,
  formatTireName,
  formatWearDelta,
  formatWearValue,
  getOutcomeMeta,
} from '../shared/raceMeta';

export interface SlideToConfirmProps {
  selectedAction: AvailableAction | null;
  busy: boolean;
  onConfirm: (action: AvailableAction) => void;
}

const CONFIRM_THRESHOLD = 0.78;

export function SlideToConfirm({ selectedAction, busy, onConfirm }: SlideToConfirmProps) {
  const trackRef = useRef<HTMLDivElement | null>(null);
  const [ratio, setRatio] = useState(0);
  const [dragging, setDragging] = useState(false);
  const startXRef = useRef(0);

  // Reset slider whenever selected action changes.
  useEffect(() => {
    setRatio(0);
    setDragging(false);
  }, [selectedAction?.actionId]);

  const ready = selectedAction !== null && !busy;
  const om = selectedAction
    ? getOutcomeMeta(selectedAction.outcome, selectedAction.causesAbandonment)
    : null;
  const isDanger = Boolean(om?.isDanger || selectedAction?.triggersRestart);
  const wearSummary = formatWearDelta(selectedAction?.wearDelta);

  function computeRatioFromClientX(clientX: number): number {
    const el = trackRef.current;
    if (!el) return 0;
    const rect = el.getBoundingClientRect();
    const maxTravel = Math.max(1, rect.width - 48);
    const delta = clientX - startXRef.current;
    return Math.max(0, Math.min(1, delta / maxTravel));
  }

  function handlePointerDown(e: React.PointerEvent<HTMLDivElement>) {
    if (!ready) return;
    e.currentTarget.setPointerCapture?.(e.pointerId);
    startXRef.current = e.clientX;
    setDragging(true);
    setRatio(0.05);
  }

  function handlePointerMove(e: React.PointerEvent<HTMLDivElement>) {
    if (!dragging || !ready) return;
    setRatio(computeRatioFromClientX(e.clientX));
  }

  function finishDrag(e: React.PointerEvent<HTMLDivElement>) {
    if (!dragging) return;
    const finalRatio = computeRatioFromClientX(e.clientX);
    setDragging(false);
    if (ready && selectedAction && finalRatio >= CONFIRM_THRESHOLD) {
      setRatio(1);
      onConfirm(selectedAction);
    } else {
      setRatio(0);
    }
  }

  function handleKeyDown(e: React.KeyboardEvent<HTMLDivElement>) {
    if (!ready || !selectedAction) return;
    if (e.key === 'Enter' || e.key === ' ' || e.key === 'ArrowRight') {
      e.preventDefault();
      setRatio(1);
      onConfirm(selectedAction);
    }
  }

  const pct = Math.round(ratio * 100);

  return (
    <footer className="shrink-0 border-t-2 border-white/12 bg-[#091529] px-3 pt-2 pb-2.5">
      <div className="mb-1.5 flex items-center justify-between gap-2 text-[11px] text-blue-100">
        {selectedAction && om ? (
          selectedAction.type === 'oil_straighten' ? (
            <span className="truncate font-semibold">
              🌀 Endireitar carro →{' '}
              <strong className="text-amber-300">
                {formatDirectionShort(selectedAction.direction ?? 0)} (PM)
              </strong>
            </span>
          ) : selectedAction.type === 'gravel_return' ? (
            <span className="truncate font-semibold">
              🪨 Brita (1ª) →{' '}
              <strong>
                {selectedAction.actionId === 'gravel-return-self'
                  ? 'Casa de saída'
                  : formatDirectionShort(selectedAction.direction ?? 0)}
              </strong>{' '}
              · <strong style={{ color: om.color }}>{om.label}</strong>
            </span>
          ) : selectedAction.type === 'pit_repair' && selectedAction.repairTrack ? (
            <span className="truncate font-semibold">
              🔧 Pit-Stop:{' '}
              <strong className="text-purple-300">
                {formatRepairTrackName(selectedAction.repairTrack)} →{' '}
                {formatWearValue(
                  selectedAction.repairTrack,
                  selectedAction.repairTargetValue ?? 0,
                )}
                {selectedAction.tireType && selectedAction.repairTrack === 'tires'
                  ? ` (${formatTireName(selectedAction.tireType)})`
                  : ''}
              </strong>
            </span>
          ) : selectedAction.type === 'pit_change_tire' && selectedAction.tireType ? (
            <span className="truncate font-semibold">
              🔄 Pit-Stop:{' '}
              <strong className="text-sky-300">
                Trocar para {formatTireName(selectedAction.tireType)}
              </strong>
            </span>
          ) : selectedAction.type === 'stay_stopped' ? (
            <span className="truncate font-semibold">
              🚧 <strong className="text-amber-300">Permanecer parado (PM)</strong>
            </span>
          ) : (
            <span className="truncate font-semibold">
              📺 {formatGear(selectedAction.gear ?? 0)}
              {selectedAction.useBrake ? '+F' : ''} ({selectedAction.steps ?? 0}c) →{' '}
              <strong style={{ color: om.color }}>
                {selectedAction.triggersRestart && !selectedAction.causesAbandonment
                  ? 'Nova Largada'
                  : om.label}
              </strong>
            </span>
          )
        ) : (
          <span className="text-blue-200/80">Selecione a jogada para liberar</span>
        )}
        {wearSummary && (
          <span className="shrink-0 font-bold text-amber-400">{wearSummary}</span>
        )}
      </div>

      <div
        ref={trackRef}
        role="slider"
        data-danger={isDanger ? 'true' : 'false'}
        tabIndex={ready ? 0 : -1}
        aria-label="Deslize para confirmar jogada"
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={pct}
        aria-disabled={!ready}
        onPointerDown={handlePointerDown}
        onPointerMove={handlePointerMove}
        onPointerUp={finishDrag}
        onPointerCancel={finishDrag}
        onKeyDown={handleKeyDown}
        className={`relative flex h-12 select-none items-center overflow-hidden rounded-full border-2 touch-none transition ${
          !ready
            ? 'cursor-not-allowed border-slate-700 bg-slate-800/90'
            : isDanger
              ? 'cursor-grab border-red-500 bg-[#450a0a] focus:ring-2 focus:ring-red-300 focus:outline-none'
              : 'cursor-grab border-emerald-500 bg-[#052e16] focus:ring-2 focus:ring-emerald-300 focus:outline-none'
        }`}
      >
        <div
          className="pointer-events-none absolute inset-y-0 left-0 transition-[width]"
          style={{
            width: `${pct}%`,
            backgroundColor: isDanger ? 'rgba(239,68,68,0.4)' : 'rgba(34,197,94,0.35)',
          }}
        />
        <div
          className={`pointer-events-none absolute inset-0 flex items-center justify-center pl-8 text-xs font-black tracking-wider ${
            !ready
              ? 'text-slate-400'
              : isDanger
                ? 'text-red-100'
                : 'text-emerald-200'
          }`}
        >
          {busy
            ? 'ENVIANDO...'
            : ready
              ? 'DESLIZE PARA CONFIRMAR >>>'
              : 'Aguardando seleção…'}
        </div>
        <div
          className={`pointer-events-none absolute top-[3px] flex h-[38px] w-[38px] items-center justify-center rounded-full text-lg font-black shadow-md ${
            !ready
              ? 'bg-slate-600 text-slate-300'
              : isDanger
                ? 'bg-red-500 text-white'
                : 'bg-emerald-500 text-slate-950'
          }`}
          style={{
            left: `calc(3px + ${ratio} * (100% - 44px))`,
          }}
        >
          »
        </div>
      </div>
    </footer>
  );
}

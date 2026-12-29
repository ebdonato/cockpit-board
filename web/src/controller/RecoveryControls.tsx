import { dirBetween } from '../shared/hexDirs';
import type { AvailableAction } from '../shared/protocol';
import { formatDirectionShort, getOutcomeMeta } from '../shared/raceMeta';

export interface RecoveryControlsProps {
  mode: 'oil_straighten' | 'gravel_return' | 'stay_stopped';
  actions: AvailableAction[];
  selectedActionId: string | null;
  onSelectAction: (action: AvailableAction) => void;
}

export function RecoveryControls({
  mode,
  actions,
  selectedActionId,
  onSelectAction,
}: RecoveryControlsProps) {
  if (mode === 'oil_straighten') {
    const sorted = [...actions].sort((a, b) => (a.direction ?? 0) - (b.direction ?? 0));
    return (
      <section
        aria-label="Recuperação de Derrapagem"
        className="flex flex-col gap-2.5 rounded-xl border-2 border-amber-400/70 bg-[#091529]/90 p-3 shadow-lg"
      >
        <div className="flex items-start justify-between gap-2">
          <div>
            <div className="text-[10px] font-black tracking-wider text-amber-300 uppercase">
              Mancha de Óleo · A-11
            </div>
            <h2 className="text-sm font-black text-white">🌀 Derrapagem — Endireitar carro</h2>
          </div>
          <span className="rounded bg-amber-500/20 px-2 py-0.5 font-mono-tabular text-[10px] font-black text-amber-200">
            PM · 0 dano
          </span>
        </div>
        <p className="text-xs text-blue-100/90">
          Escolha livremente qualquer uma das 6 direções para alinhar a frente do carro. Este turno
          é consumido em PM e você retoma em 1ª marcha no turno seguinte.
        </p>

        <div className="grid grid-cols-3 gap-2">
          {sorted.map((act) => {
            const dir = act.direction ?? 0;
            const selected = act.actionId === selectedActionId;
            const deg = dir * 60;
            return (
              <button
                key={act.actionId}
                type="button"
                aria-pressed={selected}
                onClick={() => onSelectAction(act)}
                className={`flex min-h-[68px] flex-col items-center justify-center gap-1 rounded-xl border-2 px-2 py-2 transition ${
                  selected
                    ? 'border-amber-300 bg-amber-600/35 shadow-md'
                    : 'border-white/15 bg-[#0d2244]/85 hover:border-amber-400/60'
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
                    fill={selected ? '#fef08a' : '#f59e0b'}
                  />
                </svg>
                <span className="font-mono-tabular text-xs font-black text-white">
                  {formatDirectionShort(dir)}
                </span>
                <span className="font-mono-tabular text-[10px] font-semibold text-amber-200">
                  {deg}°
                </span>
              </button>
            );
          })}
        </div>
      </section>
    );
  }

  if (mode === 'gravel_return') {
    return (
      <section
        aria-label="Retorno da Brita"
        className="flex flex-col gap-2.5 rounded-xl border-2 border-red-400/70 bg-[#091529]/90 p-3 shadow-lg"
      >
        <div className="flex items-start justify-between gap-2">
          <div>
            <div className="text-[10px] font-black tracking-wider text-red-300 uppercase">
              Atolamento na Brita · A-14
            </div>
            <h2 className="text-sm font-black text-white">🪨 Retorno da Brita (1ª marcha)</h2>
          </div>
          <span className="rounded bg-red-500/20 px-2 py-0.5 font-mono-tabular text-[10px] font-black text-red-200">
            1ª · +1 Casa
          </span>
        </div>
        <p className="text-xs text-blue-100/90">
          Escolha uma Casa de pista livre adjacente (sem cruzar Muro) ou a própria Casa de saída
          para voltar à Pista em 1ª marcha.
        </p>

        <div className="grid grid-cols-2 gap-2">
          {actions.map((act) => {
            const selected = act.actionId === selectedActionId;
            const isSelf = act.actionId === 'gravel-return-self';
            const stepDir =
              !isSelf && act.from && act.destination
                ? dirBetween(act.from, act.destination)
                : -1;
            const dir = stepDir >= 0 ? stepDir : (act.direction ?? 0);
            const om = getOutcomeMeta(act.outcome, act.causesAbandonment);
            return (
              <button
                key={act.actionId}
                type="button"
                aria-pressed={selected}
                onClick={() => onSelectAction(act)}
                className={`flex min-h-[68px] flex-col items-center justify-center gap-1 rounded-xl border-2 px-2 py-2 text-center transition ${
                  selected
                    ? 'border-blue-300 bg-[#1d4ed8] shadow-md'
                    : 'border-white/15 bg-[#0d2244]/85 hover:border-blue-400/60'
                }`}
              >
                <span className="text-xs font-black text-white">
                  {isSelf ? 'Casa de saída' : `Adjacente ${formatDirectionShort(dir)}`}
                </span>
                {act.destination && (
                  <span className="font-mono-tabular text-[10px] text-blue-200">
                    ({act.destination.q}, {act.destination.r})
                  </span>
                )}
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

  // mode === 'stay_stopped' (A-16: all exits blocked!)
  const stayAct = actions[0];
  const selected = stayAct ? stayAct.actionId === selectedActionId : false;
  return (
    <section
      aria-label="Saída bloqueada"
      className="flex flex-col gap-2.5 rounded-xl border-2 border-amber-400/70 bg-[#091529]/90 p-3 shadow-lg"
    >
      <div>
        <div className="text-[10px] font-black tracking-wider text-amber-300 uppercase">
          Bloqueio Total de Saída · A-16
        </div>
        <h2 className="text-sm font-black text-white">🚧 Nenhuma Casa livre adjacente</h2>
      </div>
      <p className="text-xs text-blue-100/90">
        Todas as Casas válidas de saída estão ocupadas por outros carros. Permaneça parado em PM
        neste turno sem causar colisão.
      </p>
      {stayAct && (
        <button
          type="button"
          aria-pressed={selected}
          onClick={() => onSelectAction(stayAct)}
          className={`flex min-h-[60px] flex-col items-center justify-center gap-0.5 rounded-xl border-2 px-3 py-2 text-center transition ${
            selected
              ? 'border-amber-300 bg-amber-600/35 shadow-md'
              : 'border-white/15 bg-[#0d2244]/85 hover:border-amber-400/60'
          }`}
        >
          <span className="text-sm font-black text-white">Permanecer parado (PM)</span>
          <span className="text-[10px] font-semibold text-amber-200">
            Mantém PM · 0 dano · passa o turno
          </span>
        </button>
      )}
    </section>
  );
}

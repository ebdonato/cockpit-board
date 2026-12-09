import type { FormEvent } from 'react';
import type { FinishRule, MaxTurnAngleDeg, RoomSettings, TurnOrderMode } from '../shared/protocol';

export interface RoomSettingsFormProps {
  settings: RoomSettings;
  disabled: boolean;
  onChange: (next: RoomSettings) => void;
  onSubmit: (e: FormEvent) => void;
}

export function RoomSettingsForm({
  settings,
  disabled,
  onChange,
  onSubmit,
}: RoomSettingsFormProps) {
  return (
    <form onSubmit={onSubmit} className="flex flex-wrap items-end gap-4">
      <label className="flex flex-col gap-1 text-xs text-slate-200">
        <span className="font-semibold text-sky-200">Total de voltas</span>
        <input
          type="number"
          min={1}
          max={15}
          disabled={disabled}
          value={settings.totalLaps}
          onChange={(e) =>
            onChange({
              ...settings,
              totalLaps: Number(e.target.value) || 1,
            })
          }
          className="font-mono-tabular w-20 rounded border border-slate-600 bg-slate-900 px-2 py-1 text-sm text-white disabled:opacity-50"
        />
      </label>

      <label className="flex flex-col gap-1 text-xs text-slate-200">
        <span className="font-semibold text-sky-200">
          Baralho climático (Sol / Chuva = 12)
        </span>
        <div className="flex items-center gap-2">
          <input
            type="range"
            min={0}
            max={12}
            aria-label="Cartas de Sol"
            disabled={disabled}
            value={settings.weatherDeck.sun}
            onChange={(e) => {
              const sun = Number(e.target.value);
              onChange({
                ...settings,
                weatherDeck: { sun, rain: 12 - sun },
              });
            }}
            className="w-28 accent-amber-400"
          />
          <span className="font-mono-tabular text-xs text-amber-200">
            {settings.weatherDeck.sun} Sol / {settings.weatherDeck.rain} Chuva
          </span>
        </div>
      </label>

      <label className="flex flex-col gap-1 text-xs text-slate-200">
        <span className="font-semibold text-sky-200">Ângulo máximo de curva</span>
        <select
          disabled={disabled}
          value={settings.maxTurnAngleDeg}
          onChange={(e) =>
            onChange({
              ...settings,
              maxTurnAngleDeg: Number(e.target.value) as MaxTurnAngleDeg,
            })
          }
          className="rounded border border-slate-600 bg-slate-900 px-2 py-1 text-sm text-white disabled:opacity-50"
        >
          <option value={60}>0°, ±60° (Padrão)</option>
          <option value={120}>0°, ±60°, ±120°</option>
        </select>
      </label>

      <label className="flex flex-col gap-1 text-xs text-slate-200">
        <span className="font-semibold text-sky-200">Ordem de turnos</span>
        <select
          disabled={disabled}
          value={settings.turnOrder}
          onChange={(e) =>
            onChange({
              ...settings,
              turnOrder: e.target.value as TurnOrderMode,
            })
          }
          className="rounded border border-slate-600 bg-slate-900 px-2 py-1 text-sm text-white disabled:opacity-50"
        >
          <option value="fixed">Fixa (ordem do grid)</option>
          <option value="dynamic">Dinâmica (por rodada)</option>
        </select>
      </label>

      <label className="flex flex-col gap-1 text-xs text-slate-200">
        <span className="font-semibold text-sky-200">Encerramento</span>
        <select
          disabled={disabled}
          value={settings.finishRule}
          onChange={(e) =>
            onChange({
              ...settings,
              finishRule: e.target.value as FinishRule,
            })
          }
          className="rounded border border-slate-600 bg-slate-900 px-2 py-1 text-sm text-white disabled:opacity-50"
        >
          <option value="all_finish">Até todos terminarem ou abandonarem</option>
          <option value="first_crosses">Ao 1º colocado cruzar</option>
        </select>
      </label>

      <button
        type="submit"
        disabled={disabled}
        className="rounded-md bg-emerald-600 px-3 py-1.5 text-xs font-bold text-white hover:bg-emerald-500 disabled:opacity-50"
      >
        Aplicar configurações
      </button>
    </form>
  );
}

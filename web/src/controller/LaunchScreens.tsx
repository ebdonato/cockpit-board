import { getCarColorSpec, pilotEquipeLabel } from '../shared/colors';
import type { CarView, RaceView } from '../shared/protocol';
import { formatGear, formatTireName, formatWeatherName } from '../shared/raceMeta';

export interface LaunchScreensProps {
  race: RaceView;
  myCar: CarView;
  isMyTurn: boolean;
  busy: boolean;
  onChooseTire: (tire: 'slick' | 'rain') => void;
  onRollLaunch: () => void;
}

export function LaunchScreens({
  race,
  myCar,
  isMyTurn,
  busy,
  onChooseTire,
  onRollLaunch,
}: LaunchScreensProps) {
  const activeCar = race.cars.find((c) => c.pilotId === race.activePilotId);

  if (race.subphase === 'tire_selection') {
    return (
      <section className="flex flex-1 flex-col gap-3 p-3">
        {/* Public 10-card weather deck composition (A-01) */}
        <div className="rounded-xl border border-sky-400/40 bg-[#091529]/85 p-3 text-center">
          <div className="text-[10px] font-black tracking-wider text-sky-300 uppercase">
            Largada Oficial · 10 Cartas Climáticas em Jogo (A-01)
          </div>
          <div className="font-mono-tabular mt-1.5 flex items-center justify-center gap-4 text-base font-black">
            <span className="text-amber-300">
              ☀️ {race.weather.sunPct}% Sol ({race.weather.sunCount})
            </span>
            <span className="text-slate-500">/</span>
            <span className="text-sky-300">
              🌧️ {race.weather.rainPct}% Chuva ({race.weather.rainCount})
            </span>
          </div>
          <p className="mt-1 text-[11px] text-blue-200/80">
            2 cartas ocultas foram descartadas antes da escolha de pneus.
          </p>
        </div>

        {/* Grid order & previous public tire choices */}
        <div className="rounded-xl border border-white/12 bg-[#091529]/75 p-2.5">
          <div className="mb-1.5 text-[10px] font-black tracking-wider text-blue-300 uppercase">
            Ordem do Grid (1..{race.cars.length})
          </div>
          <ul className="space-y-1">
            {race.cars.map((car) => {
              const spec = getCarColorSpec(car.color);
              const isTurn = car.pilotId === race.activePilotId;
              return (
                <li
                  key={car.pilotId}
                  className={`flex items-center justify-between rounded-lg px-2 py-1 text-xs ${
                    isTurn ? 'border border-amber-400/80 bg-amber-950/35' : 'bg-[#0d2244]/70'
                  }`}
                >
                  <div className="flex items-center gap-2">
                    <span className="font-mono-tabular font-black text-amber-300">
                      #{car.gridPosition}
                    </span>
                    <span
                      className="h-3 w-3 rounded-full border border-white/80"
                      style={{ backgroundColor: spec.hex }}
                    />
                    <span className="font-bold text-white">
                      {pilotEquipeLabel(car.name, car.color)}
                      {car.pilotId === myCar.pilotId ? ' (você)' : ''}
                    </span>
                  </div>
                  <span className="font-bold text-blue-100">
                    {car.tireType
                      ? car.tireType === 'slick'
                        ? '☀️ Slick'
                        : '🌧️ Biscoito'
                      : isTurn
                        ? 'Escolhendo…'
                        : 'Aguardando'}
                  </span>
                </li>
              );
            })}
          </ul>
        </div>

        {/* Tire decision cards */}
        {isMyTurn ? (
          <div className="flex flex-col gap-2">
            <p className="text-center text-xs font-extrabold text-amber-300">
              Sua vez (Grid #{myCar.gridPosition})! Escolha seus pneus de largada:
            </p>
            <div className="grid grid-cols-2 gap-2.5">
              <button
                type="button"
                disabled={busy}
                onClick={() => onChooseTire('slick')}
                className="flex flex-col items-center gap-1 rounded-2xl border-2 border-amber-400 bg-amber-500/20 px-3 py-4 text-center text-white shadow-lg hover:bg-amber-500/35 disabled:opacity-50"
              >
                <span className="text-2xl" aria-hidden="true">
                  ☀️
                </span>
                <span className="text-base font-black text-amber-200">SLICK</span>
                <span className="text-[11px] text-amber-100/90">Ideal para pista seca (Sol)</span>
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={() => onChooseTire('rain')}
                className="flex flex-col items-center gap-1 rounded-2xl border-2 border-sky-400 bg-sky-500/20 px-3 py-4 text-center text-white shadow-lg hover:bg-sky-500/35 disabled:opacity-50"
              >
                <span className="text-2xl" aria-hidden="true">
                  🌧️
                </span>
                <span className="text-base font-black text-sky-200">BISCOITO</span>
                <span className="text-[11px] text-sky-100/90">Ideal para pista molhada (Chuva)</span>
              </button>
            </div>
          </div>
        ) : (
          <div className="rounded-xl border border-white/15 bg-[#091529]/80 p-4 text-center">
            <p className="text-sm font-black text-white">
              ⏳ Aguardando {activeCar?.name ?? 'Piloto'} escolher pneus…
            </p>
            {myCar.tireType && (
              <p className="mt-1 text-xs text-emerald-300">
                Seu pneu escolhido: <strong>{formatTireName(myCar.tireType)}</strong>
              </p>
            )}
          </div>
        )}
      </section>
    );
  }

  // Subphase: start_rolls (2d6)
  const dice = myCar.lastLaunchRoll;
  const sum = dice && dice.length === 2 ? dice[0] + dice[1] : null;
  return (
    <section className="flex flex-1 flex-col gap-3 p-3">
      {/* 1st Weather Routine Result Banner (or Nova Largada notice) */}
      <div
        className={`rounded-xl border p-3 text-center ${
          race.restartCount > 0
            ? 'border-red-400/80 bg-red-950/60'
            : 'border-sky-400/50 bg-[#091529]/90'
        }`}
      >
        <div
          className={`text-[10px] font-black tracking-wider uppercase ${
            race.restartCount > 0 ? 'text-red-200' : 'text-sky-300'
          }`}
        >
          {race.restartCount > 0
            ? `🚨 Nova Largada #${race.restartCount} · Danos zerados · Clima e pneus mantidos`
            : '1ª Rotina Meteorológica Executada'}
        </div>
        <div className="mt-1 text-lg font-black text-white">
          {race.weather.currentWeather === 'rain' ? '🌧️' : '☀️'} Clima:{' '}
          {formatWeatherName(race.weather.currentWeather).toUpperCase()} · Ponto #
          {race.weather.activeWeatherPoint}
        </div>
        <p
          className={`mt-1 text-xs font-bold ${
            myCar.tireMismatch ? 'text-red-300' : 'text-emerald-300'
          }`}
        >
          {myCar.tireMismatch
            ? `Pneu ${formatTireName(myCar.tireType)} inadequado ao clima (VL reduzida para ${formatGear(myCar.vl)})`
            : `Seu pneu ${formatTireName(myCar.tireType)} está adequado (VL ${formatGear(myCar.vl)})`}
        </p>
      </div>

      {/* 2d6 Launch Trigger or Result */}
      <div className="flex flex-col items-center gap-3 rounded-xl border border-white/15 bg-[#091529]/85 p-4 text-center">
        {myCar.status === 'abandoned' ? (
          <>
            <div className="text-sm font-black text-red-300">⛔ Seu carro sofreu Abandono</div>
            <p className="text-xs text-blue-200/90">
              Você ficou sem Carro Reserva após nova colisão na largada. Sua vaga do grid permanece
              vazia enquanto os demais Pilotos realizam a Nova Largada.
            </p>
          </>
        ) : (
          <>
            <div className="text-sm font-black text-white">
              {isMyTurn
                ? `Grid #${myCar.gridPosition} — Sua vez de largar!`
                : dice
                  ? `Sua largada registrada`
                  : `⏳ Vez de ${activeCar?.name ?? 'Piloto'} largar (2d6)`}
            </div>
            <p className="text-xs text-blue-200/90">
              Soma <strong>6 a 12</strong>: engata 1ª e avança 1 Casa. Soma <strong>2 a 5</strong>:
              atrasa e fica em PM.
            </p>

            <div className="font-mono-tabular flex items-center gap-3">
              {[0, 1].map((idx) => (
                <div
                  key={idx}
                  className="flex h-14 w-14 items-center justify-center rounded-xl border-2 border-slate-300 bg-white text-2xl font-black text-slate-950 shadow-md"
                >
                  {dice ? dice[idx] : '?'}
                </div>
              ))}
            </div>

            {sum !== null && (
              <p className={`text-xs font-extrabold ${sum > 5 ? 'text-emerald-300' : 'text-amber-300'}`}>
                Soma {sum} — {sum > 5 ? 'Largou em 1ª (+1 Casa)!' : 'Atrasou na largada (PM).'}
              </p>
            )}

            {isMyTurn && (
              <button
                type="button"
                disabled={busy}
                onClick={onRollLaunch}
                className="w-full rounded-xl bg-emerald-600 px-4 py-3 text-sm font-black tracking-wide text-white shadow-lg hover:bg-emerald-500 disabled:opacity-50"
              >
                {busy ? 'Rolando…' : 'Largar (rolar 2d6)'}
              </button>
            )}
          </>
        )}
      </div>
    </section>
  );
}

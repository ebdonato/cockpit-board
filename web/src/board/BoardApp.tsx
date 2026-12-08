import { useEffect, useMemo, useState } from 'react';
import {
  ApiError,
  CockpitClient,
  CockpitSocket,
  applyPresenceUpdate,
  type ConnectionState,
} from '../shared/client';
import { getCarColorSpec } from '../shared/colors';
import type {
  FinishRule,
  MaxTurnAngleDeg,
  RoomSettings,
  RoomSnapshot,
  ServerInfo,
  TurnOrderMode,
  WsServerFrame,
} from '../shared/protocol';
import { generateQrMatrix } from '../shared/qrcode';

export interface BoardAppProps {
  client?: CockpitClient;
  wsUrl?: string;
  webSocketFactory?: (url: string) => WebSocket;
}

function QrSvg({ value }: { value: string }) {
  const qr = useMemo(() => generateQrMatrix(value), [value]);
  const margin = 2;
  const viewSize = qr.size + margin * 2;
  return (
    <svg
      role="img"
      aria-label={`QR code para ${value}`}
      viewBox={`0 0 ${viewSize} ${viewSize}`}
      className="h-44 w-44 rounded-lg bg-white p-2 shadow-md"
      shapeRendering="crispEdges"
    >
      <rect width={viewSize} height={viewSize} fill="#ffffff" />
      {qr.modules.map((row, r) =>
        row.map((dark, c) =>
          dark ? (
            <rect
              key={`${r}-${c}`}
              x={c + margin}
              y={r + margin}
              width={1}
              height={1}
              fill="#0f172a"
            />
          ) : null,
        ),
      )}
    </svg>
  );
}

function formatTurnOrder(mode: TurnOrderMode): string {
  return mode === 'fixed' ? 'Fixa (ordem do grid)' : 'Dinâmica (por rodada)';
}

function formatFinishRule(rule: FinishRule): string {
  return rule === 'all_finish'
    ? 'Até todos terminarem ou abandonarem'
    : 'Ao 1º colocado cruzar a Linha de Chegada';
}

export function BoardApp({ client: providedClient, wsUrl, webSocketFactory }: BoardAppProps) {
  const client = useMemo(() => providedClient ?? new CockpitClient(), [providedClient]);

  const [info, setInfo] = useState<ServerInfo | null>(null);
  const [room, setRoom] = useState<RoomSnapshot | null>(null);
  const [connState, setConnState] = useState<ConnectionState>('connecting');
  const [hostOpen, setHostOpen] = useState(false);
  const [draftSettings, setDraftSettings] = useState<RoomSettings | null>(null);
  const [hostBusy, setHostBusy] = useState(false);
  const [hostFeedback, setHostFeedback] = useState<string | null>(null);
  const [hostError, setHostError] = useState<string | null>(null);
  const [shutdownMsg, setShutdownMsg] = useState<string | null>(null);

  useEffect(() => {
    let active = true;
    Promise.all([client.fetchInfo(), client.fetchRoom()])
      .then(([srvInfo, snap]) => {
        if (!active) return;
        setInfo(srvInfo);
        setRoom(snap);
        setDraftSettings(snap.settings);
      })
      .catch(() => {
        // WebSocket reconnect will recover state if initial fetch fails.
      });
    return () => {
      active = false;
    };
  }, [client]);

  useEffect(() => {
    const socket = new CockpitSocket({
      url: wsUrl,
      auth: info?.isLoopback ? { type: 'host' } : { type: 'anonymous' },
      webSocketFactory,
      onConnectionChange: setConnState,
      onFrame: (frame: WsServerFrame) => {
        if (frame.type === 'snapshot' || frame.type === 'state_update') {
          setRoom(frame.room);
          setDraftSettings((prev) => prev ?? frame.room.settings);
        } else if (frame.type === 'presence') {
          setRoom((curr) =>
            curr ? applyPresenceUpdate(curr, frame.pilotId, frame.connected) : curr,
          );
        } else if (frame.type === 'shutdown') {
          setShutdownMsg(frame.message);
        }
      },
    });
    socket.connect();
    return () => socket.disconnect();
  }, [info?.isLoopback, webSocketFactory, wsUrl]);

  useEffect(() => {
    if (room) {
      setDraftSettings(room.settings);
    }
  }, [room?.seq]);

  const isHost = info?.isLoopback === true;
  const playUrl = info?.playUrl ?? '';
  const totalLaps = room?.settings.totalLaps ?? 7;

  async function handleApplySettings(e: React.FormEvent) {
    e.preventDefault();
    if (!draftSettings) return;
    setHostBusy(true);
    setHostError(null);
    setHostFeedback(null);
    try {
      const updated = await client.updateHostSettings(draftSettings);
      setRoom((curr) => (curr ? { ...curr, settings: updated } : curr));
      setHostFeedback('Configurações da Sala atualizadas.');
    } catch (err) {
      setHostError(
        err instanceof ApiError
          ? err.message
          : 'Não foi possível salvar as configurações da Sala.',
      );
    } finally {
      setHostBusy(false);
    }
  }

  async function handleRemovePilot(pilotId: string) {
    setHostBusy(true);
    setHostError(null);
    setHostFeedback(null);
    try {
      await client.removeHostPilot(pilotId);
      setHostFeedback('Piloto removido do Lobby.');
    } catch (err) {
      setHostError(
        err instanceof ApiError ? err.message : 'Não foi possível remover o Piloto.',
      );
    } finally {
      setHostBusy(false);
    }
  }

  return (
    <div className="vb-bg flex min-h-screen flex-col text-slate-100">
      {/* Faixa Superior Fixa (Variante B — Mesa Grow Clássico) */}
      <header className="flex min-h-[54px] flex-wrap items-center justify-between gap-3 border-b-2 border-[#1e425e] bg-gradient-to-b from-[#102537] to-[#0a1926] px-4 py-2">
        <div className="flex items-center gap-3">
          <div className="rounded border border-slate-400 bg-gradient-to-b from-indigo-900 to-indigo-950 px-2.5 py-0.5 text-sm font-black tracking-wider italic text-white">
            COCKPIT
          </div>
          <div>
            <div className="text-sm font-bold leading-tight text-white">
              {room?.trackName ?? 'Interlagos (Grow F-1)'}
            </div>
            <div className="text-xs text-sky-300">Modo F-1 · Sala na Rede Local</div>
          </div>
        </div>

        {/* Contador Azul de Voltas Grow */}
        <div className="flex items-center gap-1.5 rounded-md border-2 border-blue-300 bg-blue-950/90 px-2 py-1">
          <span className="rounded bg-red-600 px-1.5 py-0.5 text-[10px] font-black tracking-wide text-white">
            VOLTAS
          </span>
          <div className="font-mono-tabular flex items-center gap-1 text-xs">
            {Array.from({ length: Math.min(totalLaps + 1, 16) }, (_, i) => (
              <span
                key={i}
                className={`inline-flex h-5 w-5 items-center justify-center rounded text-[11px] font-bold ${
                  i === 0
                    ? 'bg-yellow-400 text-slate-950'
                    : 'bg-blue-900/80 text-blue-100'
                }`}
              >
                {i}
              </span>
            ))}
          </div>
        </div>

        {/* Janela Climática + Botão Recolhível do Anfitrião (EXCLUSIVO localhost) */}
        <div className="flex items-center gap-2">
          <div className="flex items-center gap-2 rounded-md border-2 border-sky-400 bg-[#0f2940] px-2.5 py-1 text-xs">
            <span className="font-bold text-amber-300">
              ☀️ {room?.settings.weatherDeck.sun ?? 6}
            </span>
            <span className="text-slate-400">/</span>
            <span className="font-bold text-sky-300">
              🌧️ {room?.settings.weatherDeck.rain ?? 6}
            </span>
          </div>

          {isHost && (
            <button
              type="button"
              onClick={() => setHostOpen((v) => !v)}
              aria-expanded={hostOpen}
              className="rounded-md border border-sky-400/70 bg-sky-950/80 px-3 py-1.5 text-xs font-bold text-sky-100 hover:bg-sky-900"
            >
              ⚙️ Anfitrião {hostOpen ? '▴' : '▾'}
            </button>
          )}
        </div>
      </header>

      {/* Faixa Horizontal Recolhível do Anfitrião — NUNCA existe no DOM na LAN */}
      {isHost && hostOpen && draftSettings && (
        <section
          aria-label="Controles do Anfitrião"
          className="border-b-2 border-sky-400/45 bg-[#0d2233] px-4 py-3"
        >
          <form
            onSubmit={handleApplySettings}
            className="mx-auto flex max-w-6xl flex-wrap items-end gap-4"
          >
            <label className="flex flex-col gap-1 text-xs text-slate-200">
              <span className="font-semibold text-sky-200">Total de voltas</span>
              <input
                type="number"
                min={1}
                max={15}
                value={draftSettings.totalLaps}
                onChange={(e) =>
                  setDraftSettings({
                    ...draftSettings,
                    totalLaps: Number(e.target.value) || 1,
                  })
                }
                className="font-mono-tabular w-20 rounded border border-slate-600 bg-slate-900 px-2 py-1 text-sm text-white"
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
                  value={draftSettings.weatherDeck.sun}
                  onChange={(e) => {
                    const sun = Number(e.target.value);
                    setDraftSettings({
                      ...draftSettings,
                      weatherDeck: { sun, rain: 12 - sun },
                    });
                  }}
                  className="w-28 accent-amber-400"
                />
                <span className="font-mono-tabular text-xs text-amber-200">
                  {draftSettings.weatherDeck.sun} Sol / {draftSettings.weatherDeck.rain} Chuva
                </span>
              </div>
            </label>

            <label className="flex flex-col gap-1 text-xs text-slate-200">
              <span className="font-semibold text-sky-200">Ângulo máximo de curva</span>
              <select
                value={draftSettings.maxTurnAngleDeg}
                onChange={(e) =>
                  setDraftSettings({
                    ...draftSettings,
                    maxTurnAngleDeg: Number(e.target.value) as MaxTurnAngleDeg,
                  })
                }
                className="rounded border border-slate-600 bg-slate-900 px-2 py-1 text-sm text-white"
              >
                <option value={60}>0°, ±60° (Padrão)</option>
                <option value={120}>0°, ±60°, ±120°</option>
              </select>
            </label>

            <label className="flex flex-col gap-1 text-xs text-slate-200">
              <span className="font-semibold text-sky-200">Ordem de turnos</span>
              <select
                value={draftSettings.turnOrder}
                onChange={(e) =>
                  setDraftSettings({
                    ...draftSettings,
                    turnOrder: e.target.value as TurnOrderMode,
                  })
                }
                className="rounded border border-slate-600 bg-slate-900 px-2 py-1 text-sm text-white"
              >
                <option value="fixed">Fixa (ordem do grid)</option>
                <option value="dynamic">Dinâmica (por rodada)</option>
              </select>
            </label>

            <label className="flex flex-col gap-1 text-xs text-slate-200">
              <span className="font-semibold text-sky-200">Encerramento</span>
              <select
                value={draftSettings.finishRule}
                onChange={(e) =>
                  setDraftSettings({
                    ...draftSettings,
                    finishRule: e.target.value as FinishRule,
                  })
                }
                className="rounded border border-slate-600 bg-slate-900 px-2 py-1 text-sm text-white"
              >
                <option value="all_finish">Até todos terminarem ou abandonarem</option>
                <option value="first_crosses">Ao 1º colocado cruzar</option>
              </select>
            </label>

            <button
              type="submit"
              disabled={hostBusy}
              className="rounded-md bg-emerald-600 px-3 py-1.5 text-xs font-bold text-white hover:bg-emerald-500 disabled:opacity-50"
            >
              Aplicar configurações
            </button>

            <a
              href="/host"
              className="ml-auto text-xs font-semibold text-sky-300 underline hover:text-sky-200"
            >
              Abrir tela dedicada do Anfitrião
            </a>
          </form>

          {hostError && (
            <p role="alert" className="mx-auto mt-2 max-w-6xl text-xs font-semibold text-red-300">
              {hostError}
            </p>
          )}
          {hostFeedback && (
            <p className="mx-auto mt-2 max-w-6xl text-xs font-semibold text-emerald-300">
              {hostFeedback}
            </p>
          )}
        </section>
      )}

      {/* Palco Principal — Cartão Central do Lobby */}
      <main className="flex flex-1 flex-col items-center justify-center p-6">
        {shutdownMsg && (
          <div
            role="alert"
            className="mb-4 max-w-xl rounded-lg border border-amber-400 bg-amber-950/90 px-4 py-3 text-sm text-amber-100"
          >
            {shutdownMsg}
          </div>
        )}

        <div className="grid w-full max-w-5xl grid-cols-1 gap-6 rounded-2xl border border-sky-500/30 bg-[#0d2233]/95 p-6 shadow-2xl md:grid-cols-[260px_1fr]">
          {/* Coluna Esquerda: QR Code + URL da LAN */}
          <div className="flex flex-col items-center justify-center gap-3 rounded-xl border border-slate-700/80 bg-[#091826] p-5 text-center">
            <span className="rounded-full bg-sky-500/20 px-3 py-0.5 text-xs font-bold tracking-wide text-sky-300">
              LOBBY DA SALA
            </span>
            {playUrl ? (
              <QrSvg value={playUrl} />
            ) : (
              <div className="flex h-44 w-44 items-center justify-center rounded-lg bg-slate-800 text-xs text-slate-400">
                Carregando QR code...
              </div>
            )}
            <p className="text-xs text-slate-300">
              Escaneie no celular para abrir o <strong>Painel de Controle</strong>
            </p>
            {playUrl && (
              <a
                href={playUrl}
                className="font-mono-tabular break-all rounded-md border border-sky-400/40 bg-slate-900 px-3 py-1.5 text-xs font-semibold text-sky-300 hover:bg-slate-800"
              >
                {playUrl}
              </a>
            )}
            {info?.offline && (
              <p className="text-[11px] text-amber-300">
                Modo offline detectado. Use o link local para testar o Painel de Controle.
              </p>
            )}
          </div>

          {/* Coluna Direita: Regras da Sala + Lista de Pilotos */}
          <div className="flex flex-col justify-between gap-5">
            <div>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h1 className="text-xl font-black tracking-tight text-white">
                  Aguardando Pilotos (1 a 6)
                </h1>
                <span className="font-mono-tabular rounded bg-slate-800 px-2 py-0.5 text-xs text-slate-300">
                  {connState === 'connected'
                    ? 'Sincronizado'
                    : connState === 'reconnecting'
                      ? 'Reconectando...'
                      : 'Conectando...'}
                </span>
              </div>

              {room && (
                <dl className="mt-3 grid grid-cols-1 gap-2 rounded-lg border border-slate-700/70 bg-[#091826]/80 p-3 text-xs sm:grid-cols-2">
                  <div>
                    <dt className="text-slate-400">Pista</dt>
                    <dd className="font-semibold text-white">{room.trackName}</dd>
                  </div>
                  <div>
                    <dt className="text-slate-400">Total de voltas</dt>
                    <dd className="font-mono-tabular font-semibold text-white">
                      {room.settings.totalLaps} voltas
                    </dd>
                  </div>
                  <div>
                    <dt className="text-slate-400">Baralho climático (12 cartas)</dt>
                    <dd className="font-mono-tabular font-semibold text-white">
                      {room.settings.weatherDeck.sun} Sol / {room.settings.weatherDeck.rain} Chuva
                    </dd>
                  </div>
                  <div>
                    <dt className="text-slate-400">Ângulo máximo de curva</dt>
                    <dd className="font-semibold text-white">
                      {room.settings.maxTurnAngleDeg === 60
                        ? '0°, ±60°'
                        : '0°, ±60°, ±120°'}
                    </dd>
                  </div>
                  <div>
                    <dt className="text-slate-400">Ordem de turnos</dt>
                    <dd className="font-semibold text-white">
                      {formatTurnOrder(room.settings.turnOrder)}
                    </dd>
                  </div>
                  <div>
                    <dt className="text-slate-400">Encerramento</dt>
                    <dd className="font-semibold text-white">
                      {formatFinishRule(room.settings.finishRule)}
                    </dd>
                  </div>
                </dl>
              )}
            </div>

            <div>
              <h2 className="mb-2 text-xs font-bold tracking-wider text-sky-300 uppercase">
                Pilotos na Sala ({room?.pilots.length ?? 0}/6)
              </h2>
              {!room || room.pilots.length === 0 ? (
                <div className="rounded-lg border border-dashed border-slate-600 bg-slate-900/40 p-4 text-center text-sm text-slate-400">
                  Nenhum Piloto entrou ainda. Escaneie o QR code ao lado para escolher seu nome e
                  cor.
                </div>
              ) : (
                <ul className="space-y-2">
                  {room.pilots.map((pilot) => {
                    const colorSpec = getCarColorSpec(pilot.color);
                    return (
                      <li
                        key={pilot.id}
                        className="flex items-center justify-between gap-3 rounded-lg border border-slate-700 bg-[#13283a] px-3 py-2"
                      >
                        <div className="flex items-center gap-2.5">
                          <span
                            className="inline-block h-4 w-4 rounded-full border border-white/80"
                            style={{ backgroundColor: colorSpec.hex }}
                            title={colorSpec.name}
                          />
                          <span className="font-bold text-white">{pilot.name}</span>
                          <span className="text-xs text-slate-300">({colorSpec.name})</span>
                        </div>
                        <div className="flex items-center gap-2">
                          <span
                            className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-bold ${
                              pilot.connected
                                ? 'bg-emerald-500/20 text-emerald-300'
                                : 'bg-amber-500/20 text-amber-300'
                            }`}
                          >
                            <span
                              className={`h-1.5 w-1.5 rounded-full ${
                                pilot.connected ? 'bg-emerald-400' : 'bg-amber-400'
                              }`}
                            />
                            {pilot.connected ? 'Conectado' : 'Desconectado'}
                          </span>
                          {isHost && (
                            <button
                              type="button"
                              disabled={hostBusy}
                              onClick={() => handleRemovePilot(pilot.id)}
                              className="rounded border border-red-500/50 bg-red-950/60 px-2 py-0.5 text-[11px] font-semibold text-red-200 hover:bg-red-900/70"
                            >
                              Remover
                            </button>
                          )}
                        </div>
                      </li>
                    );
                  })}
                </ul>
              )}
            </div>

            <nav
              aria-label="Links de referência"
              className="flex flex-wrap items-center gap-4 border-t border-slate-700/70 pt-3 text-xs text-slate-400"
            >
              <a href="/about" className="hover:text-sky-300">
                Regras F-1 & Glossário
              </a>
              <a href="/guide" className="hover:text-sky-300">
                Guia da Sala
              </a>
              <a href="/create" className="hover:text-sky-300">
                Criar Pistas e Interfaces
              </a>
            </nav>
          </div>
        </div>
      </main>

      {/* Dock Inferior Horizontal de 6 Cartões (Variante B) */}
      <footer className="grid grid-cols-2 gap-2 border-t border-[#1e425e] bg-[#0a1926] px-4 py-2.5 sm:grid-cols-3 lg:grid-cols-6">
        {Array.from({ length: 6 }, (_, idx) => {
          const pilot = room?.pilots[idx];
          if (!pilot) {
            return (
              <div
                key={`slot-${idx}`}
                className="flex h-16 items-center justify-center rounded-lg border border-dashed border-slate-700/70 bg-[#0d1f2f]/60 text-xs text-slate-500"
              >
                Vaga {idx + 1} livre
              </div>
            );
          }
          const spec = getCarColorSpec(pilot.color);
          return (
            <div
              key={pilot.id}
              className="flex h-16 flex-col justify-between overflow-hidden rounded-lg border border-slate-700 bg-[#13283a]"
            >
              <div className="h-1 w-full" style={{ backgroundColor: spec.hex }} />
              <div className="flex flex-1 items-center justify-between px-2.5">
                <span className="truncate text-sm font-bold text-white">{pilot.name}</span>
                <span
                  className={`h-2 w-2 rounded-full ${
                    pilot.connected ? 'bg-emerald-400' : 'bg-amber-400'
                  }`}
                  title={pilot.connected ? 'Conectado' : 'Desconectado'}
                />
              </div>
            </div>
          );
        })}
      </footer>
    </div>
  );
}

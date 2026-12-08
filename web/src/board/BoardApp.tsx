import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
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
  HostTracksResponse,
  MaxTurnAngleDeg,
  RoomSettings,
  RoomSnapshot,
  ServerInfo,
  TrackDefinition,
  TrackValidationError,
  TurnOrderMode,
  WsServerFrame,
} from '../shared/protocol';
import { generateQrMatrix } from '../shared/qrcode';
import { TrackBoardSvg, type BoardCarRender } from './TrackBoardSvg';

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
      className="h-40 w-40 rounded-lg bg-white p-2 shadow-md"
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

function extractValidationErrors(details: unknown): TrackValidationError[] {
  if (!details || typeof details !== 'object') return [];
  const raw = (details as { errors?: unknown }).errors;
  if (!Array.isArray(raw)) return [];
  return raw.filter(
    (item): item is TrackValidationError =>
      typeof item === 'object' &&
      item !== null &&
      typeof (item as TrackValidationError).code === 'string' &&
      typeof (item as TrackValidationError).message === 'string',
  );
}

export function BoardApp({ client: providedClient, wsUrl, webSocketFactory }: BoardAppProps) {
  const client = useMemo(() => providedClient ?? new CockpitClient(), [providedClient]);

  const [info, setInfo] = useState<ServerInfo | null>(null);
  const [room, setRoom] = useState<RoomSnapshot | null>(null);
  const [track, setTrack] = useState<TrackDefinition | null>(null);
  const [loadedTrackHash, setLoadedTrackHash] = useState<string>('');
  const [connState, setConnState] = useState<ConnectionState>('connecting');
  const [hostOpen, setHostOpen] = useState(false);
  const [lobbyOverlayMinimized, setLobbyOverlayMinimized] = useState(false);
  const [draftSettings, setDraftSettings] = useState<RoomSettings | null>(null);
  const [hostTracks, setHostTracks] = useState<HostTracksResponse | null>(null);
  const [hostBusy, setHostBusy] = useState(false);
  const [hostFeedback, setHostFeedback] = useState<string | null>(null);
  const [hostError, setHostError] = useState<string | null>(null);
  const [uploadErrors, setUploadErrors] = useState<TrackValidationError[]>([]);
  const [shutdownMsg, setShutdownMsg] = useState<string | null>(null);

  const fileInputRef = useRef<HTMLInputElement | null>(null);

  const loadActiveTrack = useCallback(async () => {
    try {
      const resp = await client.fetchTrack();
      setTrack(resp.track);
      setLoadedTrackHash(resp.trackHash);
    } catch {
      // Will retry when room snapshot refreshes trackHash.
    }
  }, [client]);

  const loadHostTracks = useCallback(async () => {
    try {
      const resp = await client.fetchHostTracks();
      setHostTracks(resp);
    } catch {
      // Ignore if not localhost or transient network error.
    }
  }, [client]);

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
    void loadActiveTrack();
    return () => {
      active = false;
    };
  }, [client, loadActiveTrack]);

  // Refetch track geometry whenever trackId or trackHash changes in RoomSnapshot.
  useEffect(() => {
    if (!room?.trackHash) return;
    if (room.trackHash !== loadedTrackHash || !track || track.id !== room.trackId) {
      void loadActiveTrack();
    }
  }, [loadActiveTrack, loadedTrackHash, room?.trackHash, room?.trackId, track]);

  const isHost = info?.isLoopback === true;

  // Fetch host track catalog (embedded + tracks/ + invalid diagnostics) when host opens ribbon.
  useEffect(() => {
    if (isHost && hostOpen) {
      void loadHostTracks();
    }
  }, [hostOpen, isHost, loadHostTracks]);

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

  const playUrl = info?.playUrl ?? '';
  const totalLaps = room?.settings.totalLaps ?? 7;

  // Preview joined Lobby pilots parked on starting grid slots 1..N on the live SVG track.
  const lobbyGridCars = useMemo<BoardCarRender[]>(() => {
    if (!track || !room || room.phase !== 'lobby') return [];
    const gridByPos = new Map(track.grid.map((g) => [g.position, g]));
    return room.pilots
      .map((pilot, idx) => {
        const slot = gridByPos.get(idx + 1);
        if (!slot) return null;
        return {
          id: pilot.id,
          name: pilot.name,
          color: pilot.color,
          position: slot.position,
          q: slot.q,
          r: slot.r,
          direction: slot.direction,
          gear: 0,
          status: 'grid' as const,
        };
      })
      .filter((c): c is NonNullable<typeof c> => c !== null);
  }, [room, track]);

  async function handleApplySettings(e: React.FormEvent) {
    e.preventDefault();
    if (!draftSettings) return;
    setHostBusy(true);
    setHostError(null);
    setHostFeedback(null);
    setUploadErrors([]);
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

  async function handleSelectTrack(trackId: string) {
    if (!trackId) return;
    setHostBusy(true);
    setHostError(null);
    setHostFeedback(null);
    setUploadErrors([]);
    try {
      const snap = await client.selectHostTrack(trackId);
      setRoom(snap);
      setDraftSettings(snap.settings);
      await loadActiveTrack();
      await loadHostTracks();
      setHostFeedback(`Pista "${snap.trackName}" carregada na Sala.`);
    } catch (err) {
      setHostError(
        err instanceof ApiError ? err.message : 'Não foi possível trocar a Pista da Sala.',
      );
    } finally {
      setHostBusy(false);
    }
  }

  async function handleUploadTrackFile(e: React.ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0];
    if (!file) return;
    setHostBusy(true);
    setHostError(null);
    setHostFeedback(null);
    setUploadErrors([]);
    try {
      const text = await file.text();
      const resp = await client.uploadHostTrack(text);
      setRoom(resp.room);
      setDraftSettings(resp.room.settings);
      await loadActiveTrack();
      await loadHostTracks();
      setHostFeedback(`Pista "${resp.track.name}" validada e carregada com sucesso.`);
    } catch (err) {
      if (err instanceof ApiError) {
        setHostError(err.message);
        setUploadErrors(extractValidationErrors(err.details));
      } else {
        setHostError('Não foi possível enviar o arquivo de Pista.');
      }
    } finally {
      setHostBusy(false);
      if (fileInputRef.current) {
        fileInputRef.current.value = '';
      }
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
    <div className="vb-bg flex h-screen w-screen flex-col overflow-hidden text-slate-100">
      {/* Faixa Superior Fixa (Variante B — Mesa Grow Clássico) */}
      <header className="flex min-h-[54px] shrink-0 flex-wrap items-center justify-between gap-3 border-b-2 border-[#1e425e] bg-gradient-to-b from-[#102537] to-[#0a1926] px-4 py-1.5">
        <div className="flex items-center gap-3">
          <div className="rounded border border-slate-400 bg-gradient-to-b from-indigo-900 to-indigo-950 px-2.5 py-0.5 text-sm font-black tracking-wider italic text-white">
            COCKPIT
          </div>
          <div>
            <div className="text-sm font-bold leading-tight text-white">
              {room?.trackName ?? track?.name ?? 'Interlagos (Grow F-1)'}
            </div>
            <div className="text-xs text-sky-300">
              Modo F-1 · {track?.orientation ?? 'flat-top'}
            </div>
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
          className="max-h-[45vh] shrink-0 overflow-y-auto border-b-2 border-sky-400/45 bg-[#0d2233] px-4 py-3"
        >
          <div className="mx-auto flex max-w-6xl flex-col gap-3">
            {/* Linha 1: Seleção e Upload de Pista (*.track.json) */}
            <div className="flex flex-wrap items-end gap-3 border-b border-slate-700/70 pb-3">
              <label className="flex flex-col gap-1 text-xs text-slate-200">
                <span className="font-semibold text-sky-200">Selecionar Pista</span>
                <select
                  aria-label="Selecionar Pista"
                  disabled={hostBusy || room?.phase !== 'lobby'}
                  value={room?.trackId ?? hostTracks?.activeTrackId ?? 'interlagos-f1'}
                  onChange={(e) => void handleSelectTrack(e.target.value)}
                  className="min-w-[230px] rounded border border-slate-600 bg-slate-900 px-2 py-1 text-sm text-white disabled:opacity-50"
                >
                  {(hostTracks?.tracks ?? []).length > 0 ? (
                    hostTracks?.tracks.map((t) => (
                      <option key={t.id} value={t.id}>
                        {t.name} ({t.orientation} · {t.cellCount} Casas)
                      </option>
                    ))
                  ) : (
                    <option value={room?.trackId ?? 'interlagos-f1'}>
                      {room?.trackName ?? 'Interlagos (Grow F-1)'}
                    </option>
                  )}
                </select>
              </label>

              <label className="flex flex-col gap-1 text-xs text-slate-200">
                <span className="font-semibold text-sky-200">
                  Enviar arquivo de Pista (*.track.json)
                </span>
                <input
                  ref={fileInputRef}
                  type="file"
                  accept=".json,.track.json,application/json"
                  aria-label="Enviar arquivo de Pista"
                  disabled={hostBusy}
                  onChange={(e) => void handleUploadTrackFile(e)}
                  className="block w-64 cursor-pointer rounded border border-slate-600 bg-slate-900 px-2 py-1 text-xs text-slate-200 file:mr-2 file:rounded file:border-0 file:bg-sky-700 file:px-2 file:py-0.5 file:text-xs file:font-bold file:text-white hover:file:bg-sky-600"
                />
              </label>

              <button
                type="button"
                disabled={hostBusy}
                onClick={() => void loadHostTracks()}
                className="rounded border border-slate-600 bg-slate-800 px-2.5 py-1.5 text-xs font-semibold text-slate-200 hover:bg-slate-700"
              >
                Atualizar pasta tracks/
              </button>

              <a
                href="/host"
                className="ml-auto text-xs font-semibold text-sky-300 underline hover:text-sky-200"
              >
                Abrir tela dedicada do Anfitrião
              </a>
            </div>

            {/* Diagnósticos de arquivos inválidos descobertos em tracks/ */}
            {hostTracks && hostTracks.invalidTracks.length > 0 && (
              <div
                role="status"
                className="rounded-lg border border-amber-500/50 bg-amber-950/50 px-3 py-2 text-xs text-amber-100"
              >
                <p className="font-bold text-amber-300">
                  Arquivos de Pista inválidos ignorados em tracks/ ({hostTracks.invalidTracks.length}):
                </p>
                <ul className="mt-1 space-y-1">
                  {hostTracks.invalidTracks.map((diag) => (
                    <li key={diag.fileName}>
                      <span className="font-mono-tabular font-bold">{diag.fileName}</span>:{' '}
                      {diag.errors.map((ve) => `[${ve.code}] ${ve.message}`).join(' · ')}
                    </li>
                  ))}
                </ul>
              </div>
            )}

            {/* Linha 2: 5 Configurações Oficiais da Sala */}
            <form onSubmit={handleApplySettings} className="flex flex-wrap items-end gap-4">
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
            </form>

            {hostError && (
              <div
                role="alert"
                className="rounded-lg border border-red-500/60 bg-red-950/60 px-3 py-2 text-xs text-red-100"
              >
                <p className="font-bold text-red-200">{hostError}</p>
                {uploadErrors.length > 0 && (
                  <ul className="mt-1 list-disc space-y-0.5 pl-4">
                    {uploadErrors.map((ve, idx) => (
                      <li key={`${ve.code}-${idx}`}>
                        <span className="font-mono-tabular font-bold">[{ve.code}]</span>{' '}
                        {ve.coord ? `(${ve.coord.q}, ${ve.coord.r}) ` : ''}
                        {ve.element ? `${ve.element}: ` : ''}
                        {ve.message}
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            )}
            {hostFeedback && (
              <p className="text-xs font-semibold text-emerald-300">{hostFeedback}</p>
            )}
          </div>
        </section>
      )}

      {/* Palco Principal 16:9 — Tabuleiro SVG Procedural + Cartão Flutuante do Lobby */}
      <main className="relative flex min-h-0 flex-1 items-center justify-center overflow-hidden">
        {/* Renderização SVG 100% Procedural da Pista ativa */}
        <div className="absolute inset-0">
          {track ? (
            <TrackBoardSvg track={track} cars={lobbyGridCars} weather="sun" />
          ) : (
            <div className="flex h-full w-full items-center justify-center text-sm text-slate-400">
              Carregando traçado da Pista...
            </div>
          )}
        </div>

        {shutdownMsg && (
          <div
            role="alert"
            className="absolute top-3 z-20 max-w-xl rounded-lg border border-amber-400 bg-amber-950/95 px-4 py-3 text-sm text-amber-100 shadow-xl"
          >
            {shutdownMsg}
          </div>
        )}

        {/* Botão para alternar visualização desobstruída do Tabuleiro no Lobby */}
        {(!room || room.phase === 'lobby') && lobbyOverlayMinimized && (
          <button
            type="button"
            onClick={() => setLobbyOverlayMinimized(false)}
            className="absolute right-4 bottom-4 z-10 rounded-lg border border-sky-400/70 bg-[#0d2233]/95 px-4 py-2 text-xs font-bold text-sky-100 shadow-lg hover:bg-sky-950"
          >
            Mostrar Lobby & QR Code
          </button>
        )}

        {/* Cartão Central do Lobby sobre o Tabuleiro vivo */}
        {(!room || room.phase === 'lobby') && !lobbyOverlayMinimized && (
          <div className="relative z-10 mx-4 grid max-h-[calc(100%-24px)] w-full max-w-4xl grid-cols-1 gap-5 overflow-y-auto rounded-2xl border border-sky-500/40 bg-[#0d2233]/92 p-5 shadow-2xl backdrop-blur-sm md:grid-cols-[230px_1fr]">
            {/* Coluna Esquerda: QR Code + URL da LAN */}
            <div className="flex flex-col items-center justify-center gap-2.5 rounded-xl border border-slate-700/80 bg-[#091826]/95 p-4 text-center">
              <span className="rounded-full bg-sky-500/20 px-3 py-0.5 text-xs font-bold tracking-wide text-sky-300">
                LOBBY DA SALA
              </span>
              {playUrl ? (
                <QrSvg value={playUrl} />
              ) : (
                <div className="flex h-40 w-40 items-center justify-center rounded-lg bg-slate-800 text-xs text-slate-400">
                  Carregando QR code...
                </div>
              )}
              <p className="text-xs text-slate-300">
                Escaneie no celular para abrir o <strong>Painel de Controle</strong>
              </p>
              {playUrl && (
                <a
                  href={playUrl}
                  className="font-mono-tabular break-all rounded-md border border-sky-400/40 bg-slate-900 px-2.5 py-1 text-xs font-semibold text-sky-300 hover:bg-slate-800"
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
            <div className="flex flex-col justify-between gap-4">
              <div>
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <h1 className="text-lg font-black tracking-tight text-white">
                    Aguardando Pilotos (1 a 6)
                  </h1>
                  <div className="flex items-center gap-2">
                    <span className="font-mono-tabular rounded bg-slate-800 px-2 py-0.5 text-xs text-slate-300">
                      {connState === 'connected'
                        ? 'Sincronizado'
                        : connState === 'reconnecting'
                          ? 'Reconectando...'
                          : 'Conectando...'}
                    </span>
                    <button
                      type="button"
                      onClick={() => setLobbyOverlayMinimized(true)}
                      className="rounded border border-slate-600 bg-slate-800/80 px-2 py-0.5 text-[11px] font-semibold text-slate-200 hover:bg-slate-700"
                    >
                      Ver Pista
                    </button>
                  </div>
                </div>

                {room && (
                  <dl className="mt-2.5 grid grid-cols-1 gap-2 rounded-lg border border-slate-700/70 bg-[#091826]/85 p-2.5 text-xs sm:grid-cols-2">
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
                <h2 className="mb-1.5 text-xs font-bold tracking-wider text-sky-300 uppercase">
                  Pilotos na Sala ({room?.pilots.length ?? 0}/6)
                </h2>
                {!room || room.pilots.length === 0 ? (
                  <div className="rounded-lg border border-dashed border-slate-600 bg-slate-900/40 p-3 text-center text-xs text-slate-400">
                    Nenhum Piloto entrou ainda. Escaneie o QR code ao lado para escolher seu nome e
                    cor.
                  </div>
                ) : (
                  <ul className="space-y-1.5">
                    {room.pilots.map((pilot) => {
                      const colorSpec = getCarColorSpec(pilot.color);
                      return (
                        <li
                          key={pilot.id}
                          className="flex items-center justify-between gap-3 rounded-lg border border-slate-700 bg-[#13283a] px-3 py-1.5"
                        >
                          <div className="flex items-center gap-2.5">
                            <span
                              className="inline-block h-3.5 w-3.5 rounded-full border border-white/80"
                              style={{ backgroundColor: colorSpec.hex }}
                              title={colorSpec.name}
                            />
                            <span className="text-sm font-bold text-white">{pilot.name}</span>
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
                                onClick={() => void handleRemovePilot(pilot.id)}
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
                className="flex flex-wrap items-center gap-4 border-t border-slate-700/70 pt-2.5 text-xs text-slate-400"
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
        )}
      </main>

      {/* Dock Inferior Horizontal de 6 Cartões (Variante B) */}
      <footer className="grid shrink-0 grid-cols-2 gap-2 border-t border-[#1e425e] bg-[#0a1926] px-4 py-2 sm:grid-cols-3 lg:grid-cols-6">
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

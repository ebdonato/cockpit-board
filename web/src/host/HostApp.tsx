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
  AutosaveStatus,
  EventTransition,
  FinishRule,
  HostExtras,
  HostNetworkResponse,
  HostTracksResponse,
  HostTransferResponse,
  HostUisResponse,
  MaxTurnAngleDeg,
  RoomPhase,
  RoomSettings,
  RoomSnapshot,
  ServerInfo,
  TrackValidationError,
  TurnOrderMode,
  WsServerFrame,
} from '../shared/protocol';
import { triggerJsonDownload } from '../shared/download';
import { QrCodeSvg } from '../shared/QrCodeSvg';
import { formatGear, formatTireShort, formatWeatherName } from '../shared/raceMeta';
import { formatEventSummary } from './eventFormat';
import { TransferQrModal } from './TransferQrModal';

export interface HostAppProps {
  client?: CockpitClient;
  wsUrl?: string;
  webSocketFactory?: (url: string) => WebSocket;
}

function formatPhaseLabel(phase: RoomPhase): string {
  switch (phase) {
    case 'lobby':
      return 'Lobby';
    case 'starting':
      return 'Largada';
    case 'racing':
      return 'Em Corrida';
    case 'paused':
      return 'Corrida Pausada';
    case 'seat_claim':
      return 'Retomada de Assentos';
    case 'finished':
      return 'Encerrada';
  }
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

type PendingConfirm =
  | null
  | { kind: 'finish_early' }
  | { kind: 'cancel' }
  | { kind: 'reset' }
  | { kind: 'abandon'; pilotId: string; pilotName: string }
  | { kind: 'load_save'; filename: string; rawJson: string }
  | { kind: 'shutdown' };

export function HostApp({ client: providedClient, wsUrl, webSocketFactory }: HostAppProps) {
  const client = useMemo(() => providedClient ?? new CockpitClient(), [providedClient]);

  const [info, setInfo] = useState<ServerInfo | null>(null);
  const [room, setRoom] = useState<RoomSnapshot | null>(null);
  const [hostExtras, setHostExtras] = useState<HostExtras>({ canUndo: false, undoDepth: 0 });
  const [autosaveStatus, setAutosaveStatus] = useState<AutosaveStatus | null>(null);
  const [networkInfo, setNetworkInfo] = useState<HostNetworkResponse | null>(null);
  const [connectHelpOpen, setConnectHelpOpen] = useState(false);
  const [shutdownMsg, setShutdownMsg] = useState<string | null>(null);
  const [integrityWarning, setIntegrityWarning] = useState<string | null>(null);
  const [hostTracks, setHostTracks] = useState<HostTracksResponse | null>(null);
  const [hostUis, setHostUis] = useState<HostUisResponse | null>(null);
  const [draftSettings, setDraftSettings] = useState<RoomSettings | null>(null);
  const [transitions, setTransitions] = useState<EventTransition[]>([]);
  const [connState, setConnState] = useState<ConnectionState>('connecting');
  const [busy, setBusy] = useState(false);
  const [feedback, setFeedback] = useState<string | null>(null);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const [uploadErrors, setUploadErrors] = useState<TrackValidationError[]>([]);
  const [transferModal, setTransferModal] = useState<HostTransferResponse | null>(null);
  const [pendingConfirm, setPendingConfirm] = useState<PendingConfirm>(null);

  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const saveFileInputRef = useRef<HTMLInputElement | null>(null);

  const loadHostData = useCallback(async () => {
    try {
      const [status, tracks, uis, evResp, autosave, network] = await Promise.all([
        client.fetchHostStatus().catch(() => null),
        client.fetchHostTracks().catch(() => null),
        client.fetchHostUis().catch(() => null),
        client.fetchEvents(0).catch(() => null),
        client.fetchHostAutosave().catch(() => null),
        client.fetchHostNetwork().catch(() => null),
      ]);
      if (status) {
        setHostExtras(status);
        if (status.autosave) setAutosaveStatus(status.autosave);
      }
      if (autosave) setAutosaveStatus(autosave);
      if (network && Array.isArray(network.candidates)) setNetworkInfo(network);
      if (tracks) setHostTracks(tracks);
      if (uis && uis.slots && Array.isArray(uis.packs)) setHostUis(uis);
      if (evResp) setTransitions(evResp.transitions);
    } catch {
      // Handled gracefully per-call.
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
        if (srvInfo.isLoopback) {
          void loadHostData();
        }
      })
      .catch(() => {
        // WS reconnect or retry recovers state.
      });
    return () => {
      active = false;
    };
  }, [client, loadHostData]);

  const isLoopback = info?.isLoopback === true;

  useEffect(() => {
    if (!isLoopback) return;
    const socket = new CockpitSocket({
      url: wsUrl,
      auth: { type: 'host' },
      webSocketFactory,
      onConnectionChange: setConnState,
      onFrame: (frame: WsServerFrame) => {
        if (frame.type === 'snapshot') {
          setRoom(frame.room);
          setDraftSettings((prev) => prev ?? frame.room.settings);
          if (frame.host) {
            setHostExtras(frame.host);
            if (frame.host.autosave) setAutosaveStatus(frame.host.autosave);
          }
        } else if (frame.type === 'state_update') {
          setRoom(frame.room);
          setDraftSettings(frame.room.settings);
          if (frame.host) {
            setHostExtras(frame.host);
            if (frame.host.autosave) setAutosaveStatus(frame.host.autosave);
          }
          setTransitions((prev) => {
            const next = [...prev.filter((t) => t.seq !== frame.seq), { seq: frame.seq, events: frame.events }];
            return next.slice(-100);
          });
        } else if (frame.type === 'presence') {
          setRoom((curr) =>
            curr ? applyPresenceUpdate(curr, frame.pilotId, frame.connected) : curr,
          );
        } else if (frame.type === 'ui_changed') {
          setHostUis((curr) => (curr ? { ...curr, slots: frame.slots } : curr));
          setInfo((curr) => (curr ? { ...curr, uiSlots: frame.slots } : curr));
        } else if (frame.type === 'network_changed') {
          setInfo((curr) =>
            curr
              ? {
                  ...curr,
                  activeIp: frame.activeIp,
                  playUrl: frame.playUrl,
                  lanUrls: frame.lanUrls,
                  offline: frame.offline,
                }
              : curr,
          );
          void client
            .fetchHostNetwork()
            .then((net) => {
              if (net && Array.isArray(net.candidates)) setNetworkInfo(net);
            })
            .catch(() => {});
        } else if (frame.type === 'shutdown') {
          setShutdownMsg(frame.message);
        }
      },
    });
    socket.connect();
    return () => socket.disconnect();
  }, [isLoopback, webSocketFactory, wsUrl]);

  async function runHostAction(action: () => Promise<void>, successMessage?: string) {
    setBusy(true);
    setErrorMsg(null);
    setFeedback(null);
    setUploadErrors([]);
    try {
      await action();
      if (successMessage) setFeedback(successMessage);
    } catch (err) {
      if (err instanceof ApiError) {
        setErrorMsg(err.message);
        setUploadErrors(extractValidationErrors(err.details));
      } else {
        setErrorMsg('Não foi possível executar o comando do Anfitrião.');
      }
    } finally {
      setBusy(false);
    }
  }

  // LAN / non-loopback friendly guard
  if (info && !info.isLoopback) {
    return (
      <div className="vb-bg flex min-h-screen flex-col items-center justify-center p-6 text-slate-100">
        <div className="w-full max-w-lg rounded-2xl border-2 border-red-400/60 bg-[#0d2233] p-6 text-center shadow-2xl">
          <div className="text-3xl" aria-hidden="true">
            🔒
          </div>
          <h1 className="mt-2 text-xl font-black text-white">
            Acesso restrito ao computador local
          </h1>
          <p className="mt-2 text-sm text-slate-300">
            O <strong>Painel do Anfitrião</strong> funciona exclusivamente em{' '}
            <code className="font-mono-tabular text-sky-300">localhost</code> (
            <code className="font-mono-tabular">127.0.0.1</code> /{' '}
            <code className="font-mono-tabular">::1</code>) no computador onde a{' '}
            <strong>Sala</strong> está em execução.
          </p>
          <div className="mt-5 flex justify-center gap-3">
            <a
              href="/"
              className="rounded-lg bg-sky-600 px-4 py-2 text-sm font-bold text-white hover:bg-sky-500"
            >
              Abrir Tabuleiro
            </a>
            <a
              href="/play"
              className="rounded-lg border border-slate-600 bg-slate-800 px-4 py-2 text-sm font-bold text-slate-200 hover:bg-slate-700"
            >
              Painel de Controle
            </a>
          </div>
        </div>
      </div>
    );
  }

  const race = room?.race ?? null;
  const isRaceActive = room?.phase === 'starting' || room?.phase === 'racing' || room?.phase === 'paused';
  const isSeatClaim = room?.phase === 'seat_claim';
  const canExportSave = room !== null && room.phase !== 'lobby';
  const activeSeatCars = race
    ? race.cars.filter((c) => c.status !== 'finished' && c.status !== 'abandoned')
    : [];
  const claimedActiveSeatCount = room
    ? activeSeatCars.filter((c) => room.pilots.find((p) => p.id === c.pilotId)?.seatClaimed).length
    : 0;
  const allActiveSeatsClaimed =
    activeSeatCars.length > 0 && claimedActiveSeatCount === activeSeatCars.length;
  const recentTransitions = [...transitions].reverse().slice(0, 20);

  async function performLoadSave(rawJson: string) {
    setIntegrityWarning(null);
    await runHostAction(async () => {
      const res = await client.loadHostSave(rawJson);
      setRoom(res.room);
      setDraftSettings(res.room.settings);
      setHostExtras({ canUndo: false, undoDepth: 0 });
      if (res.integrity.warning) {
        setIntegrityWarning(res.integrity.warning);
      }
      await loadHostData();
    }, 'Arquivo de Partida carregado com sucesso.');
  }

  async function handleSelectSaveFile(e: React.ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0];
    if (!file) return;
    const text = await file.text();
    if (saveFileInputRef.current) saveFileInputRef.current.value = '';
    if (isRaceActive || isSeatClaim) {
      setPendingConfirm({ kind: 'load_save', filename: file.name, rawJson: text });
      return;
    }
    await performLoadSave(text);
  }

  return (
    <div className="vb-bg min-h-screen text-slate-100">
      <header className="border-b-2 border-[#1e425e] bg-gradient-to-b from-[#102537] to-[#0a1926] px-5 py-3">
        <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-3">
            <span className="rounded border border-slate-400 bg-gradient-to-b from-indigo-900 to-indigo-950 px-2.5 py-0.5 text-sm font-black tracking-wider italic text-white">
              COCKPIT
            </span>
            <div>
              <h1 className="text-base font-black text-white">Painel do Anfitrião</h1>
              <p className="text-xs text-sky-300">
                Operação presencial exclusiva em localhost · {room?.trackName ?? 'Interlagos (Grow F-1)'}
              </p>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2 text-xs">
            {room && (
              <span
                className={`rounded-full px-3 py-1 font-black ${
                  room.phase === 'paused'
                    ? 'bg-amber-500/25 text-amber-200'
                    : room.phase === 'finished'
                      ? 'bg-emerald-500/25 text-emerald-200'
                      : 'bg-sky-500/20 text-sky-200'
                }`}
              >
                {formatPhaseLabel(room.phase)} · seq #{room.seq}
              </span>
            )}
            <span className="rounded-full bg-slate-800 px-2.5 py-1 font-semibold text-slate-300">
              {shutdownMsg ? 'Encerrado' : connState === 'connected' ? 'Sincronizado' : 'Conectando...'}
            </span>
            <a
              href="/"
              className="rounded-lg bg-sky-700 px-3 py-1.5 font-bold text-white hover:bg-sky-600"
            >
              Abrir Tabuleiro
            </a>
            <button
              type="button"
              disabled={busy || Boolean(shutdownMsg)}
              onClick={() => setPendingConfirm({ kind: 'shutdown' })}
              className="rounded-lg border border-red-500/60 bg-red-950/70 px-3 py-1.5 font-bold text-red-200 hover:bg-red-900/80 disabled:opacity-45"
            >
              ⏻ Encerrar aplicativo
            </button>
          </div>
        </div>
      </header>

      <main className="mx-auto flex max-w-6xl flex-col gap-5 p-5">
        {shutdownMsg && (
          <div
            role="alert"
            className="rounded-2xl border-2 border-amber-400 bg-amber-950/90 px-5 py-4 text-sm font-bold text-amber-100 shadow-2xl"
          >
            <p className="text-base font-black text-amber-200">⏻ {shutdownMsg}</p>
            <p className="mt-1 text-xs font-normal text-amber-100/90">
              O servidor local foi encerrado com segurança e todas as telas conectadas foram
              notificadas. Você já pode fechar esta aba.
            </p>
          </div>
        )}
        {errorMsg && (
          <div role="alert" className="rounded-xl border border-red-500/60 bg-red-950/70 px-4 py-3 text-sm text-red-100">
            <p className="font-bold text-red-200">{errorMsg}</p>
            {uploadErrors.length > 0 && (
              <ul className="mt-1 list-disc space-y-0.5 pl-5 text-xs">
                {uploadErrors.map((ve, idx) => (
                  <li key={`${ve.code}-${idx}`}>
                    <span className="font-mono-tabular font-bold">[{ve.code}]</span> {ve.message}
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}
        {feedback && (
          <div role="status" className="rounded-xl border border-emerald-500/50 bg-emerald-950/60 px-4 py-2.5 text-sm font-semibold text-emerald-200">
            {feedback}
          </div>
        )}
        {integrityWarning && (
          <div
            role="status"
            className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-amber-400/70 bg-amber-950/65 px-4 py-2.5 text-xs font-semibold text-amber-100"
          >
            <span>⚠️ {integrityWarning}</span>
            <button
              type="button"
              onClick={() => setIntegrityWarning(null)}
              className="rounded px-2 py-0.5 text-[11px] font-bold text-amber-200 hover:bg-amber-900"
            >
              Fechar aviso
            </button>
          </div>
        )}

        {/* Confirmação inline para ações críticas */}
        {pendingConfirm && (
          <div
            role="alertdialog"
            aria-label="Confirmação do Anfitrião"
            className="flex flex-wrap items-center justify-between gap-3 rounded-xl border-2 border-amber-400/80 bg-amber-950/80 px-4 py-3 text-sm text-amber-100"
          >
            <p className="font-bold">
              {pendingConfirm.kind === 'finish_early' &&
                'Encerrar a corrida antecipadamente? A classificação final será fechada pela regra oficial (A-15).'}
              {pendingConfirm.kind === 'cancel' &&
                'Cancelar a corrida e voltar ao Lobby sem classificação? Os Pilotos conectados permanecerão na Sala.'}
              {pendingConfirm.kind === 'reset' &&
                'Resetar a Sala? Todos os assentos serão limpos e os aparelhos conectados serão desconectados.'}
              {pendingConfirm.kind === 'abandon' &&
                `Declarar Abandono manual para ${pendingConfirm.pilotName}? O carro será removido da Pista.`}
              {pendingConfirm.kind === 'load_save' &&
                `Já há uma corrida ativa. Deseja substituí-la carregando "${pendingConfirm.filename}"? Os celulares conectados irão automaticamente para Retomada de Assentos.`}
              {pendingConfirm.kind === 'shutdown' &&
                (isRaceActive || isSeatClaim
                  ? 'Encerrar o Cockpit Digital agora? Há uma corrida em andamento: o auto-save atômico (autosave.save.json) será concluído automaticamente e todas as telas serão avisadas. Se preferir, exporte o Arquivo de Partida antes de encerrar.'
                  : 'Encerrar o Cockpit Digital? Todas as telas conectadas receberão o aviso de encerramento.')}
            </p>
            <div className="flex flex-wrap items-center gap-2">
              {pendingConfirm.kind === 'shutdown' && (isRaceActive || isSeatClaim) && (
                <button
                  type="button"
                  disabled={busy}
                  onClick={() =>
                    void runHostAction(async () => {
                      const { blob, filename } = await client.exportHostSave();
                      triggerJsonDownload(blob, filename);
                    }, 'Arquivo de Partida exportado. Você já pode encerrar o aplicativo com segurança.')
                  }
                  className="rounded-lg border border-sky-400/70 bg-sky-900/80 px-3 py-1.5 text-xs font-black text-sky-100 hover:bg-sky-800"
                >
                  💾 Exportar Arquivo de Partida antes de encerrar
                </button>
              )}
              <button
                type="button"
                disabled={busy}
                onClick={() => setPendingConfirm(null)}
                className="rounded-lg border border-slate-500 bg-slate-800 px-3 py-1.5 text-xs font-bold text-slate-200 hover:bg-slate-700"
              >
                Voltar
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={() => {
                  const current = pendingConfirm;
                  setPendingConfirm(null);
                  if (current.kind === 'finish_early') {
                    void runHostAction(async () => {
                      const res = await client.finishHostRaceEarly();
                      setRoom(res.room);
                    }, 'Corrida encerrada antecipadamente.');
                  } else if (current.kind === 'cancel') {
                    void runHostAction(async () => {
                      const res = await client.cancelHostRace();
                      setRoom(res.room);
                      setHostExtras({ canUndo: false, undoDepth: 0 });
                    }, 'Corrida cancelada. Pilotos retornaram ao Lobby.');
                  } else if (current.kind === 'reset') {
                    void runHostAction(async () => {
                      const res = await client.resetHostRoom();
                      setRoom(res.room);
                      setHostExtras({ canUndo: false, undoDepth: 0 });
                    }, 'Sala resetada.');
                  } else if (current.kind === 'abandon') {
                    void runHostAction(async () => {
                      const res = await client.abandonHostPilot(current.pilotId);
                      setRoom(res.room);
                    }, `Abandono manual declarado para ${current.pilotName}.`);
                  } else if (current.kind === 'load_save') {
                    void performLoadSave(current.rawJson);
                  } else if (current.kind === 'shutdown') {
                    void runHostAction(async () => {
                      const res = await client.shutdownHostApp();
                      setShutdownMsg(res.message);
                    });
                  }
                }}
                className="rounded-lg bg-red-600 px-3.5 py-1.5 text-xs font-black text-white hover:bg-red-500"
              >
                {pendingConfirm.kind === 'finish_early' && 'Confirmar Encerramento'}
                {pendingConfirm.kind === 'cancel' && 'Confirmar Cancelamento'}
                {pendingConfirm.kind === 'reset' && 'Confirmar Reset'}
                {pendingConfirm.kind === 'abandon' && 'Confirmar Abandono'}
                {pendingConfirm.kind === 'load_save' && 'Confirmar Carregamento'}
                {pendingConfirm.kind === 'shutdown' && 'Confirmar Encerramento do Aplicativo'}
              </button>
            </div>
          </div>
        )}

        {/* 1. Controles de Condução da Sala */}
        <section className="rounded-2xl border border-sky-500/35 bg-[#0d2233] p-5 shadow-xl">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <h2 className="text-sm font-black tracking-wider text-sky-300 uppercase">
                Controle da Corrida
              </h2>
              {race && (
                <p className="mt-0.5 text-xs text-slate-300">
                  Volta do líder: {race.leaderLap}/{room?.settings.totalLaps ?? 7} · Clima:{' '}
                  {formatWeatherName(race.weather.currentWeather)}
                  {race.weather.activeWeatherPoint > 0
                    ? ` · Ponto #${race.weather.activeWeatherPoint}`
                    : ''}
                </p>
              )}
            </div>

            <div className="flex flex-wrap items-center gap-2">
              {room?.phase === 'lobby' && (
                <>
                  <button
                    type="button"
                    disabled={busy || room.pilots.length < 1}
                    onClick={() =>
                      void runHostAction(async () => {
                        const snap = await client.startHostRace();
                        setRoom(snap);
                      }, 'Corrida iniciada!')
                    }
                    className="rounded-lg bg-emerald-600 px-4 py-2 text-xs font-black text-white hover:bg-emerald-500 disabled:opacity-45"
                  >
                    🏁 Iniciar Corrida
                  </button>
                  <button
                    type="button"
                    disabled={busy || room.pilots.length === 0}
                    onClick={() => setPendingConfirm({ kind: 'reset' })}
                    className="rounded-lg border border-red-500/50 bg-red-950/60 px-3 py-2 text-xs font-bold text-red-200 hover:bg-red-900/70 disabled:opacity-45"
                  >
                    Resetar Sala
                  </button>
                </>
              )}

              {isRaceActive && (
                <>
                  {room?.phase === 'paused' ? (
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() =>
                        void runHostAction(async () => {
                          const snap = await client.resumeHostRace();
                          setRoom(snap);
                        }, 'Corrida retomada.')
                      }
                      className="rounded-lg bg-emerald-600 px-4 py-2 text-xs font-black text-white hover:bg-emerald-500"
                    >
                      ▶ Retomar Corrida
                    </button>
                  ) : (
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() =>
                        void runHostAction(async () => {
                          const snap = await client.pauseHostRace();
                          setRoom(snap);
                        }, 'Corrida Pausada.')
                      }
                      className="rounded-lg bg-amber-600 px-4 py-2 text-xs font-black text-white hover:bg-amber-500"
                    >
                      ⏸️ Pausar Corrida
                    </button>
                  )}

                  <button
                    type="button"
                    disabled={busy || !hostExtras.canUndo}
                    onClick={() =>
                      void runHostAction(async () => {
                        const res = await client.undoHostAction();
                        setRoom(res.room);
                        const status = await client.fetchHostStatus().catch(() => null);
                        if (status) setHostExtras(status);
                      }, 'Desfazer aplicado com sucesso.')
                    }
                    className="rounded-lg border border-amber-400/60 bg-amber-950/60 px-3.5 py-2 text-xs font-bold text-amber-100 hover:bg-amber-900/70 disabled:cursor-not-allowed disabled:opacity-45"
                  >
                    ↩️ Desfazer ({hostExtras.undoDepth})
                  </button>

                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => setPendingConfirm({ kind: 'finish_early' })}
                    className="rounded-lg border border-sky-400/50 bg-sky-950/60 px-3 py-2 text-xs font-bold text-sky-100 hover:bg-sky-900/70"
                  >
                    Encerrar antecipadamente
                  </button>

                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => setPendingConfirm({ kind: 'cancel' })}
                    className="rounded-lg border border-red-500/50 bg-red-950/60 px-3 py-2 text-xs font-bold text-red-200 hover:bg-red-900/70"
                  >
                    Cancelar para o Lobby
                  </button>
                </>
              )}

              {isSeatClaim && (
                <>
                  <span className="font-mono-tabular rounded-full bg-sky-500/20 px-3 py-1 text-xs font-black text-sky-200">
                    {claimedActiveSeatCount}/{activeSeatCars.length} ativos reivindicados
                  </span>
                  <button
                    type="button"
                    disabled={busy || !allActiveSeatsClaimed}
                    onClick={() =>
                      void runHostAction(async () => {
                        const snap = await client.resumeHostRace();
                        setRoom(snap);
                      }, 'Corrida retomada com sucesso!')
                    }
                    className="rounded-lg bg-emerald-600 px-4 py-2 text-xs font-black text-white hover:bg-emerald-500 disabled:cursor-not-allowed disabled:opacity-45"
                  >
                    ▶ Retomar Corrida
                  </button>
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => setPendingConfirm({ kind: 'cancel' })}
                    className="rounded-lg border border-red-500/50 bg-red-950/60 px-3 py-2 text-xs font-bold text-red-200 hover:bg-red-900/70"
                  >
                    Cancelar para o Lobby
                  </button>
                </>
              )}

              {room?.phase === 'finished' && (
                <>
                  <button
                    type="button"
                    disabled={busy}
                    onClick={() =>
                      void runHostAction(async () => {
                        const res = await client.newHostRaceSameGroup();
                        setRoom(res.room);
                        setHostExtras({ canUndo: false, undoDepth: 0 });
                      }, 'Sala pronta para Nova Corrida com o mesmo grupo.')
                    }
                    className="rounded-lg bg-emerald-600 px-4 py-2 text-xs font-black text-white hover:bg-emerald-500"
                  >
                    Nova Corrida (mesmo grupo)
                  </button>

                  <button
                    type="button"
                    disabled={busy}
                    onClick={() => setPendingConfirm({ kind: 'reset' })}
                    className="rounded-lg border border-red-500/50 bg-red-950/60 px-3.5 py-2 text-xs font-bold text-red-200 hover:bg-red-900/70"
                  >
                    Resetar Sala
                  </button>

                  {hostExtras.canUndo && (
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() =>
                        void runHostAction(async () => {
                          const res = await client.undoHostAction();
                          setRoom(res.room);
                        }, 'Última jogada desfeita.')
                      }
                      className="rounded-lg border border-amber-400/60 bg-amber-950/60 px-3 py-2 text-xs font-bold text-amber-100 hover:bg-amber-900/70"
                    >
                      ↩️ Desfazer ({hostExtras.undoDepth})
                    </button>
                  )}
                </>
              )}
            </div>
          </div>

          {hostExtras.undoBlockedByLaunch && !hostExtras.canUndo && isRaceActive && (
            <p className="mt-2.5 text-xs text-amber-300/90">
              ℹ️ Desfazer bloqueado neste ponto: rolagens 2d6 já reveladas da largada não podem ser
              revertidas.
            </p>
          )}
        </section>

        {/* 1b. Arquivo de Partida (*.save.json) e Auto-save local */}
        <section className="rounded-2xl border border-slate-700/80 bg-[#0d2233] p-5 shadow-xl">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <h2 className="text-sm font-black tracking-wider text-sky-300 uppercase">
                Arquivo de Partida (*.save.json) & Auto-save
              </h2>
              <p className="mt-0.5 text-xs text-slate-400">
                Exporte a corrida em arquivo único com Pista embutida sem interromper a Sala ou
                carregue uma partida salva de outro computador.
              </p>
            </div>

            <div className="flex flex-wrap items-center gap-2">
              <button
                type="button"
                disabled={busy || !canExportSave}
                onClick={() =>
                  void runHostAction(async () => {
                    const { blob, filename } = await client.exportHostSave();
                    triggerJsonDownload(blob, filename);
                  }, 'Arquivo de Partida exportado.')
                }
                className="rounded-lg border border-sky-400/60 bg-sky-950/70 px-3.5 py-2 text-xs font-black text-sky-100 hover:bg-sky-900 disabled:cursor-not-allowed disabled:opacity-45"
              >
                💾 Exportar Arquivo de Partida
              </button>

              <label className="inline-flex cursor-pointer items-center rounded-lg border border-emerald-400/60 bg-emerald-950/60 px-3.5 py-2 text-xs font-black text-emerald-100 hover:bg-emerald-900/70">
                <span>📂 Carregar Arquivo de Partida (*.save.json)</span>
                <input
                  ref={saveFileInputRef}
                  type="file"
                  accept=".json,.save.json,application/json"
                  aria-label="Carregar Arquivo de Partida"
                  disabled={busy}
                  onChange={(e) => void handleSelectSaveFile(e)}
                  className="sr-only"
                />
              </label>
            </div>
          </div>

          {room?.phase === 'lobby' && autosaveStatus?.available && autosaveStatus.summary && (
            <div className="mt-4 flex flex-wrap items-center justify-between gap-3 rounded-xl border-2 border-emerald-400/60 bg-emerald-950/45 px-4 py-3 text-xs">
              <div>
                <p className="font-black text-emerald-200">
                  💾 Última corrida interrompida disponível para retomada
                </p>
                <p className="mt-0.5 text-emerald-100/90">
                  {autosaveStatus.summary.trackName} · Volta {autosaveStatus.summary.leaderLap}/
                  {autosaveStatus.summary.totalLaps} · Rodada {autosaveStatus.summary.round} ·{' '}
                  {autosaveStatus.summary.activePilotCount} carro(s) ativo(s)
                </p>
              </div>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  disabled={busy}
                  onClick={() =>
                    void runHostAction(async () => {
                      setIntegrityWarning(null);
                      const res = await client.resumeHostAutosave();
                      setRoom(res.room);
                      setDraftSettings(res.room.settings);
                      if (res.integrity.warning) {
                        setIntegrityWarning(res.integrity.warning);
                      }
                    }, 'Auto-save carregado para Retomada de Assentos.')
                  }
                  className="rounded-lg bg-emerald-600 px-3.5 py-1.5 text-xs font-black text-white hover:bg-emerald-500"
                >
                  Retomar última corrida interrompida
                </button>
                <button
                  type="button"
                  disabled={busy}
                  onClick={() =>
                    void runHostAction(async () => {
                      const st = await client.discardHostAutosave();
                      setAutosaveStatus(st);
                    }, 'Auto-save descartado.')
                  }
                  className="rounded-lg border border-slate-500 bg-slate-800 px-3 py-1.5 text-xs font-bold text-slate-200 hover:bg-slate-700"
                >
                  Descartar
                </button>
              </div>
            </div>
          )}

          {autosaveStatus?.corrupt && (
            <div
              role="alert"
              className="mt-4 flex flex-wrap items-center justify-between gap-3 rounded-xl border border-amber-400/70 bg-amber-950/60 px-4 py-2.5 text-xs text-amber-100"
            >
              <span>⚠️ {autosaveStatus.corruptError ?? 'Auto-save corrompido detectado no boot.'}</span>
              <button
                type="button"
                disabled={busy}
                onClick={() =>
                  void runHostAction(async () => {
                    const st = await client.discardHostAutosave();
                    setAutosaveStatus(st);
                  }, 'Auto-save corrompido descartado.')
                }
                className="rounded border border-amber-400/60 bg-amber-900/70 px-3 py-1 text-xs font-bold text-amber-100 hover:bg-amber-800"
              >
                Descartar auto-save corrompido
              </button>
            </div>
          )}

          {autosaveStatus?.storageDegraded && autosaveStatus.storageWarning && (
            <p className="mt-3 text-xs font-semibold text-amber-300">
              ⚠️ {autosaveStatus.storageWarning}
            </p>
          )}
        </section>

        {/* 1c. Rede Local (LAN), IPv4 anti-VPN, Modo Offline, Diretório de Dados e Ajuda de Conexão */}
        <section className="rounded-2xl border border-slate-700/80 bg-[#0d2233] p-5 shadow-xl">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <h2 className="text-sm font-black tracking-wider text-sky-300 uppercase">
                Rede Local (LAN) & QR Code
              </h2>
              <p className="mt-0.5 text-xs text-slate-400">
                Troque o IPv4 anunciado ou atualize os adaptadores de rede em tempo real sem
                reiniciar a Sala.
              </p>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <button
                type="button"
                disabled={busy || Boolean(shutdownMsg)}
                onClick={() =>
                  void runHostAction(async () => {
                    const updated = await client.refreshHostNetwork();
                    setNetworkInfo(updated);
                    setInfo((curr) =>
                      curr
                        ? {
                            ...curr,
                            activeIp: updated.activeIp,
                            playUrl: updated.playUrl,
                            lanUrls: updated.lanUrls,
                            offline: updated.offline,
                          }
                        : curr,
                    );
                  }, 'Lista de IPs da rede local atualizada.')
                }
                className="rounded-lg border border-sky-400/60 bg-sky-950/70 px-3 py-1.5 text-xs font-bold text-sky-100 hover:bg-sky-900"
              >
                🔄 Atualizar IPs
              </button>
            </div>
          </div>

          <div className="mt-3 flex flex-wrap items-end gap-4">
            <label className="flex flex-col gap-1 text-xs text-slate-200">
              <span className="font-semibold text-sky-200">Selecionar IP da LAN</span>
              <select
                aria-label="Selecionar IP da LAN"
                disabled={busy || Boolean(shutdownMsg)}
                value={networkInfo?.manualOverride ? networkInfo.activeIp : 'auto'}
                onChange={(e) => {
                  const val = e.target.value;
                  void runHostAction(async () => {
                    const updated = await client.selectHostNetwork(
                      val === 'auto' ? { auto: true } : { ip: val },
                    );
                    setNetworkInfo(updated);
                    setInfo((curr) =>
                      curr
                        ? {
                            ...curr,
                            activeIp: updated.activeIp,
                            playUrl: updated.playUrl,
                            lanUrls: updated.lanUrls,
                            offline: updated.offline,
                          }
                        : curr,
                    );
                  }, 'IP do QR code atualizado no Tabuleiro em tempo real.');
                }}
                className="min-w-[270px] rounded border border-slate-600 bg-slate-900 px-2.5 py-1.5 text-sm text-white disabled:opacity-50"
              >
                <option value="auto">
                  Automático (anti-VPN
                  {networkInfo && !networkInfo.manualOverride && networkInfo.activeIp
                    ? ` · ${networkInfo.activeIp}`
                    : ''}
                  )
                </option>
                {(networkInfo?.candidates ?? []).map((cand) => (
                  <option key={`${cand.ip}-${cand.interfaceName}`} value={cand.ip}>
                    {cand.ip} — {cand.interfaceName} (
                    {cand.kind === 'lan' ? 'LAN' : cand.kind === 'vpn' ? 'VPN' : 'Virtual'})
                  </option>
                ))}
              </select>
            </label>

            <div className="text-xs">
              <div className="text-slate-400">URL atual do QR Code (Painel de Controle)</div>
              <a
                href={networkInfo?.playUrl ?? info?.playUrl ?? '/play'}
                className="font-mono-tabular font-bold text-sky-300 underline hover:text-sky-200"
              >
                {networkInfo?.playUrl ?? info?.playUrl ?? 'http://localhost:8080/play'}
              </a>
            </div>
          </div>

          {networkInfo?.vpnDetected && networkInfo.vpnWarning && (
            <div
              role="status"
              className="mt-3 rounded-xl border border-amber-400/60 bg-amber-950/50 px-3.5 py-2 text-xs text-amber-100"
            >
              ⚠️ {networkInfo.vpnWarning}
            </div>
          )}

          {networkInfo?.ipLost && networkInfo.ipLostWarning && (
            <div
              role="alert"
              className="mt-3 rounded-xl border border-red-400/60 bg-red-950/55 px-3.5 py-2 text-xs font-semibold text-red-100"
            >
              ⚠️ {networkInfo.ipLostWarning}
            </div>
          )}

          {(networkInfo?.offline || info?.offline) && (
            <div className="mt-3 flex flex-wrap items-center justify-between gap-3 rounded-xl border border-sky-400/50 bg-[#091826] px-4 py-3 text-xs">
              <div>
                <p className="font-black text-sky-200">
                  📡 Modo offline ativo — sem rede local detectada
                </p>
                <p className="mt-0.5 text-slate-300">
                  A Sala funciona normalmente no computador local e verifica automaticamente se o
                  Wi-Fi voltar.
                </p>
              </div>
              <a
                href={networkInfo?.localPlayUrl ?? '/play'}
                className="rounded-lg bg-sky-700 px-3 py-1.5 font-bold text-white hover:bg-sky-600"
              >
                Testar Painel de Controle localmente (/play)
              </a>
            </div>
          )}

          {networkInfo?.effectiveDataDir && (
            <div className="mt-3 rounded-xl border border-slate-700/80 bg-[#091826] px-3.5 py-2.5 text-xs text-slate-300">
              <span className="font-semibold text-sky-200">Diretório de dados efetivo:</span>{' '}
              <code className="font-mono-tabular break-all text-slate-100">
                {networkInfo.effectiveDataDir}
              </code>
              {networkInfo.usingFallbackDir && (
                <span className="ml-2 rounded-full bg-amber-500/20 px-2 py-0.5 text-[10px] font-bold text-amber-200">
                  Fallback do SO (pasta do executável somente leitura)
                </span>
              )}
              {networkInfo.storageDegraded && networkInfo.storageWarning && (
                <p className="mt-1 font-semibold text-amber-300">⚠️ {networkInfo.storageWarning}</p>
              )}
            </div>
          )}

          <div className="mt-3">
            <button
              type="button"
              aria-expanded={connectHelpOpen}
              onClick={() => setConnectHelpOpen((v) => !v)}
              className="text-xs font-bold text-sky-300 underline hover:text-sky-200"
            >
              {connectHelpOpen ? '▾' : '▸'} Celulares não conseguem conectar?
            </button>
            {connectHelpOpen && (
              <div className="mt-2 rounded-xl border border-slate-700 bg-[#091826] p-3.5 text-xs text-slate-200">
                <ul className="list-disc space-y-1.5 pl-4">
                  <li>
                    Confirme que o computador do <strong>Anfitrião</strong> e os celulares dos{' '}
                    <strong>Pilotos</strong> estão no mesmo Wi-Fi (evite redes de visitantes com
                    isolamento de clientes/AP no roteador).
                  </li>
                  <li>
                    Se houver <strong>VPN</strong> ativa neste computador, desative-a temporariamente
                    ou selecione o IP da placa Wi-Fi/Ethernet no seletor acima.
                  </li>
                  <li>
                    Verifique o <strong>firewall</strong> do sistema operacional (Windows Defender,
                    macOS ou UFW) permitindo conexões de entrada na rede privada para o{' '}
                    <strong>Cockpit Digital</strong> — o aplicativo nunca altera regras de firewall
                    automaticamente.
                  </li>
                  <li>
                    Ao digitar manualmente no celular, use <code className="font-mono-tabular">http://</code>{' '}
                    (não <code className="font-mono-tabular">https://</code>) e a porta exibida no
                    QR code.
                  </li>
                </ul>
              </div>
            )}
          </div>
        </section>

        <div className="grid grid-cols-1 gap-5 lg:grid-cols-2">
          {/* 2. Pilotos na Sala */}
          <section className="rounded-2xl border border-slate-700/80 bg-[#0d2233] p-5 shadow-xl">
            <div className="mb-3 flex items-center justify-between">
              <h2 className="text-sm font-black tracking-wider text-sky-300 uppercase">
                Pilotos na Sala ({room?.pilots.length ?? 0}/6)
              </h2>
              {room?.phase === 'lobby' && info?.playUrl && (
                <a
                  href={info.playUrl}
                  className="font-mono-tabular text-xs font-semibold text-sky-300 underline"
                >
                  {info.playUrl}
                </a>
              )}
            </div>

            {(room?.phase === 'lobby' || room?.phase === 'seat_claim') && info?.playUrl && (
              <div className="mb-4 flex items-center gap-4 rounded-xl border border-slate-700 bg-[#091826] p-3">
                <QrCodeSvg value={info.playUrl} className="h-24 w-24 shrink-0 rounded-lg bg-white p-1.5" />
                <div className="text-xs text-slate-300">
                  <p className="font-bold text-white">
                    {room.phase === 'seat_claim'
                      ? 'QR Code de Retomada de Assentos'
                      : 'QR Code de entrada na Sala'}
                  </p>
                  <p className="mt-1">
                    {room.phase === 'seat_claim'
                      ? 'Pilotos em novos celulares escaneiam para reivindicar seu carro ativo.'
                      : 'Os Pilotos escaneiam para abrir o Painel de Controle no celular.'}
                  </p>
                </div>
              </div>
            )}

            {!room || room.pilots.length === 0 ? (
              <p className="rounded-lg border border-dashed border-slate-600 p-4 text-center text-xs text-slate-400">
                Nenhum Piloto conectado na Sala ainda.
              </p>
            ) : (
              <ul className="space-y-2">
                {room.pilots.map((pilot) => {
                  const spec = getCarColorSpec(pilot.color);
                  const car = race?.cars.find((c) => c.pilotId === pilot.id);
                  const canAbandon =
                    (isRaceActive || isSeatClaim) &&
                    car !== undefined &&
                    car.status !== 'abandoned' &&
                    car.status !== 'finished';
                  const isInactiveCar =
                    car !== undefined && (car.status === 'abandoned' || car.status === 'finished');

                  return (
                    <li
                      key={pilot.id}
                      className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-700 bg-[#13283a] px-3 py-2.5 text-xs"
                    >
                      <div className="flex items-center gap-2.5">
                        <span
                          className="h-3.5 w-3.5 shrink-0 rounded-full border border-white/80"
                          style={{ backgroundColor: spec.hex }}
                        />
                        <div>
                          <div className="font-bold text-white">
                            {pilot.name}{' '}
                            <span className="font-normal text-slate-300">({spec.name})</span>
                          </div>
                          {car && (
                            <div className="font-mono-tabular text-[11px] text-sky-200">
                              P{car.position} · V{car.lap}/{room.settings.totalLaps} ·{' '}
                              {formatGear(car.gear)} · VL{car.vl} · {formatTireShort(car.tireType)}
                              {car.status === 'abandoned' ? ' · ABANDONO' : ''}
                              {car.status === 'finished' ? ' · FINALIZOU' : ''}
                            </div>
                          )}
                        </div>
                      </div>

                      <div className="flex flex-wrap items-center gap-1.5">
                        {isSeatClaim ? (
                          isInactiveCar ? (
                            <span className="rounded-full bg-slate-700 px-2 py-0.5 text-[10px] font-bold text-slate-300">
                              {car?.status === 'abandoned'
                                ? 'Abandono (informativo)'
                                : 'Finalizou (informativo)'}
                            </span>
                          ) : (
                            <span
                              className={`rounded-full px-2 py-0.5 text-[10px] font-bold ${
                                pilot.seatClaimed
                                  ? 'bg-emerald-500/20 text-emerald-300'
                                  : 'bg-amber-500/20 text-amber-300'
                              }`}
                            >
                              {pilot.seatClaimed ? 'Reivindicado' : 'Aguardando assento'}
                            </span>
                          )
                        ) : (
                          <span
                            className={`rounded-full px-2 py-0.5 text-[10px] font-bold ${
                              pilot.connected
                                ? 'bg-emerald-500/20 text-emerald-300'
                                : 'bg-amber-500/20 text-amber-300'
                            }`}
                          >
                            {pilot.connected ? 'Conectado' : 'Desconectado'}
                          </span>
                        )}

                        {room.phase === 'lobby' && (
                          <button
                            type="button"
                            disabled={busy}
                            onClick={() =>
                              void runHostAction(async () => {
                                await client.removeHostPilot(pilot.id);
                              }, `${pilot.name} removido do Lobby.`)
                            }
                            className="rounded border border-red-500/50 bg-red-950/60 px-2 py-1 text-[11px] font-bold text-red-200 hover:bg-red-900/70"
                          >
                            Remover
                          </button>
                        )}

                        {isSeatClaim && !isInactiveCar && pilot.seatClaimed && (
                          <button
                            type="button"
                            disabled={busy}
                            onClick={() =>
                              void runHostAction(async () => {
                                await client.removeHostPilot(pilot.id);
                              }, `Assento de ${pilot.name} desvinculado.`)
                            }
                            className="rounded border border-amber-400/60 bg-amber-950/60 px-2 py-1 text-[11px] font-bold text-amber-100 hover:bg-amber-900"
                          >
                            Desvincular
                          </button>
                        )}

                        {room.phase !== 'lobby' && !isSeatClaim && (
                          <button
                            type="button"
                            disabled={busy}
                            onClick={() =>
                              void runHostAction(async () => {
                                const tr = await client.createHostPilotTransfer(pilot.id);
                                setTransferModal(tr);
                              })
                            }
                            className="rounded border border-sky-400/50 bg-sky-950/70 px-2 py-1 text-[11px] font-bold text-sky-100 hover:bg-sky-900"
                          >
                            Transferir
                          </button>
                        )}

                        {canAbandon && (
                          <button
                            type="button"
                            disabled={busy}
                            onClick={() =>
                              setPendingConfirm({
                                kind: 'abandon',
                                pilotId: pilot.id,
                                pilotName: pilot.name,
                              })
                            }
                            className="rounded border border-red-500/50 bg-red-950/60 px-2 py-1 text-[11px] font-bold text-red-200 hover:bg-red-900/70"
                          >
                            Abandono
                          </button>
                        )}
                      </div>
                    </li>
                  );
                })}
              </ul>
            )}
          </section>

          {/* 3. Histórico Recente (Buffer Circular de 100 Transições) */}
          <section className="rounded-2xl border border-slate-700/80 bg-[#0d2233] p-5 shadow-xl">
            <div className="mb-3 flex items-center justify-between">
              <h2 className="text-sm font-black tracking-wider text-sky-300 uppercase">
                Histórico Recente
              </h2>
              <button
                type="button"
                disabled={busy}
                onClick={() =>
                  void runHostAction(async () => {
                    const evResp = await client.fetchEvents(0);
                    setTransitions(evResp.transitions);
                  })
                }
                className="rounded border border-slate-600 bg-slate-800 px-2 py-1 text-[11px] font-semibold text-slate-200 hover:bg-slate-700"
              >
                Atualizar
              </button>
            </div>

            {recentTransitions.length === 0 ? (
              <p className="rounded-lg border border-dashed border-slate-600 p-4 text-center text-xs text-slate-400">
                Nenhuma transição registrada ainda.
              </p>
            ) : (
              <ul className="max-h-72 space-y-1.5 overflow-y-auto pr-1 text-xs">
                {recentTransitions.map((tr) => (
                  <li
                    key={tr.seq}
                    className="flex items-start gap-2 rounded-lg border border-slate-700/70 bg-[#091826] px-3 py-1.5"
                  >
                    <span className="font-mono-tabular shrink-0 rounded bg-slate-800 px-1.5 py-0.5 text-[10px] font-bold text-sky-300">
                      #{tr.seq}
                    </span>
                    <div className="text-slate-200">
                      {tr.events.length === 0
                        ? 'Atualização de fase da Sala'
                        : tr.events.map((ev) => formatEventSummary(ev, room)).join(' · ')}
                    </div>
                  </li>
                ))}
              </ul>
            )}
          </section>
        </div>

        {/* 4. Pista e Configurações da Sala */}
        {draftSettings && (
          <section className="rounded-2xl border border-slate-700/80 bg-[#0d2233] p-5 shadow-xl">
            <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
              <h2 className="text-sm font-black tracking-wider text-sky-300 uppercase">
                Pista e Configurações da Sala
              </h2>
              {room?.phase !== 'lobby' && (
                <span className="text-xs text-slate-400">
                  Alterações disponíveis apenas no Lobby.
                </span>
              )}
            </div>

            <div className="mb-4 flex flex-wrap items-end gap-3 border-b border-slate-700/70 pb-4">
              <label className="flex flex-col gap-1 text-xs text-slate-200">
                <span className="font-semibold text-sky-200">Selecionar Pista</span>
                <select
                  aria-label="Selecionar Pista"
                  disabled={busy || room?.phase !== 'lobby'}
                  value={room?.trackId ?? hostTracks?.activeTrackId ?? 'interlagos-f1'}
                  onChange={(e) => {
                    const id = e.target.value;
                    void runHostAction(async () => {
                      const snap = await client.selectHostTrack(id);
                      setRoom(snap);
                      setDraftSettings(snap.settings);
                      await loadHostData();
                    }, 'Pista alterada com sucesso.');
                  }}
                  className="min-w-[240px] rounded border border-slate-600 bg-slate-900 px-2.5 py-1.5 text-sm text-white disabled:opacity-50"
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
                <span className="font-semibold text-sky-200">Enviar Pista (*.track.json)</span>
                <input
                  ref={fileInputRef}
                  type="file"
                  accept=".json,.track.json,application/json"
                  disabled={busy || room?.phase !== 'lobby'}
                  onChange={(e) => {
                    const file = e.target.files?.[0];
                    if (!file) return;
                    void runHostAction(async () => {
                      const text = await file.text();
                      const resp = await client.uploadHostTrack(text);
                      setRoom(resp.room);
                      setDraftSettings(resp.room.settings);
                      await loadHostData();
                    }, 'Pista validada e carregada na Sala.');
                    if (fileInputRef.current) fileInputRef.current.value = '';
                  }}
                  className="block w-64 rounded border border-slate-600 bg-slate-900 px-2 py-1 text-xs text-slate-200 file:mr-2 file:rounded file:border-0 file:bg-sky-700 file:px-2 file:py-0.5 file:text-xs file:font-bold file:text-white disabled:opacity-50"
                />
              </label>
            </div>

            <form
              onSubmit={(e) => {
                e.preventDefault();
                void runHostAction(async () => {
                  const updated = await client.updateHostSettings(draftSettings);
                  setRoom((curr) => (curr ? { ...curr, settings: updated } : curr));
                }, 'Configurações da Sala atualizadas.');
              }}
              className="flex flex-wrap items-end gap-4"
            >
              <label className="flex flex-col gap-1 text-xs text-slate-200">
                <span className="font-semibold text-sky-200">Total de voltas</span>
                <input
                  type="number"
                  min={1}
                  max={15}
                  disabled={busy || room?.phase !== 'lobby'}
                  value={draftSettings.totalLaps}
                  onChange={(e) =>
                    setDraftSettings({ ...draftSettings, totalLaps: Number(e.target.value) || 1 })
                  }
                  className="font-mono-tabular w-20 rounded border border-slate-600 bg-slate-900 px-2 py-1 text-sm text-white disabled:opacity-50"
                />
              </label>

              <label className="flex flex-col gap-1 text-xs text-slate-200">
                <span className="font-semibold text-sky-200">Baralho climático (12 cartas)</span>
                <div className="flex items-center gap-2">
                  <input
                    type="range"
                    min={0}
                    max={12}
                    disabled={busy || room?.phase !== 'lobby'}
                    value={draftSettings.weatherDeck.sun}
                    onChange={(e) => {
                      const sun = Number(e.target.value);
                      setDraftSettings({ ...draftSettings, weatherDeck: { sun, rain: 12 - sun } });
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
                  disabled={busy || room?.phase !== 'lobby'}
                  value={draftSettings.maxTurnAngleDeg}
                  onChange={(e) =>
                    setDraftSettings({
                      ...draftSettings,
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
                  disabled={busy || room?.phase !== 'lobby'}
                  value={draftSettings.turnOrder}
                  onChange={(e) =>
                    setDraftSettings({
                      ...draftSettings,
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
                  disabled={busy || room?.phase !== 'lobby'}
                  value={draftSettings.finishRule}
                  onChange={(e) =>
                    setDraftSettings({
                      ...draftSettings,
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
                disabled={busy || room?.phase !== 'lobby'}
                className="rounded-lg bg-emerald-600 px-3.5 py-1.5 text-xs font-bold text-white hover:bg-emerald-500 disabled:opacity-45"
              >
                Aplicar configurações
              </button>
            </form>
          </section>
        )}

        {/* 5. Pacotes Locais de Interface (uis/) — troca dinâmica sem encerrar a Sala */}
        <section className="rounded-2xl border border-slate-700/80 bg-[#0d2233] p-5 shadow-xl">
          <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
            <div>
              <h2 className="text-sm font-black tracking-wider text-sky-300 uppercase">
                Pacotes de Interface (uis/)
              </h2>
              <p className="mt-0.5 text-xs text-slate-400">
                Alterne Tabuleiro (/) e Painel de Controle (/play) a qualquer momento sem encerrar a
                Sala. A rota <code className="font-mono-tabular text-sky-300">/host</code> é sempre
                oficial.
              </p>
            </div>
            <button
              type="button"
              disabled={busy}
              onClick={() =>
                void runHostAction(async () => {
                  const uis = await client.fetchHostUis();
                  setHostUis(uis);
                }, 'Pasta uis/ atualizada.')
              }
              className="rounded border border-slate-600 bg-slate-800 px-2.5 py-1 text-xs font-semibold text-slate-200 hover:bg-slate-700"
            >
              Atualizar pasta uis/
            </button>
          </div>

          <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
            <label className="flex flex-col gap-1 text-xs text-slate-200">
              <span className="font-semibold text-sky-200">Interface do Tabuleiro (/)</span>
              <select
                aria-label="Interface do Tabuleiro (/)"
                disabled={busy}
                value={hostUis?.slots?.board ?? info?.uiSlots?.board ?? 'official'}
                onChange={(e) => {
                  const board = e.target.value;
                  void runHostAction(async () => {
                    const res = await client.selectHostUis({ board });
                    setHostUis((curr) => (curr ? { ...curr, slots: res.slots } : curr));
                    setInfo((curr) => (curr ? { ...curr, uiSlots: res.slots } : curr));
                  }, 'Interface do Tabuleiro atualizada. Navegadores conectados foram notificados.');
                }}
                className="rounded border border-slate-600 bg-slate-900 px-2.5 py-1.5 text-sm text-white disabled:opacity-50"
              >
                <option value="official">Oficial embutida (Mesa Grow Clássico)</option>
                {(hostUis?.packs ?? [])
                  .filter((p) => p.hasBoard)
                  .map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.name} (v{p.version} · {p.id})
                    </option>
                  ))}
              </select>
            </label>

            <label className="flex flex-col gap-1 text-xs text-slate-200">
              <span className="font-semibold text-sky-200">
                Interface do Painel de Controle (/play)
              </span>
              <select
                aria-label="Interface do Painel de Controle (/play)"
                disabled={busy}
                value={hostUis?.slots?.controller ?? info?.uiSlots?.controller ?? 'official'}
                onChange={(e) => {
                  const controller = e.target.value;
                  void runHostAction(async () => {
                    const res = await client.selectHostUis({ controller });
                    setHostUis((curr) => (curr ? { ...curr, slots: res.slots } : curr));
                    setInfo((curr) => (curr ? { ...curr, uiSlots: res.slots } : curr));
                  }, 'Interface do Painel de Controle atualizada. Celulares conectados foram notificados.');
                }}
                className="rounded border border-slate-600 bg-slate-900 px-2.5 py-1.5 text-sm text-white disabled:opacity-50"
              >
                <option value="official">Oficial embutida (Painel Grow Clássico)</option>
                {(hostUis?.packs ?? [])
                  .filter((p) => p.hasController)
                  .map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.name} (v{p.version} · {p.id})
                    </option>
                  ))}
              </select>
            </label>
          </div>

          {hostUis && (hostUis.invalidPacks ?? []).length > 0 && (
            <div
              role="status"
              className="mt-4 rounded-lg border border-amber-500/50 bg-amber-950/50 px-3 py-2.5 text-xs text-amber-100"
            >
              <p className="font-bold text-amber-300">
                Pacotes de interface inválidos ignorados em uis/ ({hostUis.invalidPacks.length}):
              </p>
              <ul className="mt-1 space-y-1">
                {hostUis.invalidPacks.map((diag) => (
                  <li key={diag.slug}>
                    <span className="font-mono-tabular font-bold">{diag.fileName}</span>:{' '}
                    {diag.errors.map((ve) => `[${ve.code}] ${ve.message}`).join(' · ')}
                  </li>
                ))}
              </ul>
            </div>
          )}
        </section>

        <footer className="flex flex-wrap items-center justify-center gap-5 pt-2 text-xs text-slate-400">
          <a href="/" className="hover:text-sky-300">
            Tabuleiro
          </a>
          <a href="/about" className="hover:text-sky-300">
            Regras F-1 & Glossário
          </a>
          <a href="/guide" className="hover:text-sky-300">
            Guia da Sala
          </a>
          <a href="/create" className="hover:text-sky-300">
            Criar Pistas e Interfaces
          </a>
        </footer>
      </main>

      {transferModal && (
        <TransferQrModal transfer={transferModal} onClose={() => setTransferModal(null)} />
      )}
    </div>
  );
}

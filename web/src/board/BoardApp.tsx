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
  CarStatus,
  FinishRule,
  GameEvent,
  HostExtras,
  HostNetworkResponse,
  HostTracksResponse,
  HostTransferResponse,
  IntentFrame,
  MaxTurnAngleDeg,
  RoomSettings,
  RoomSnapshot,
  ServerInfo,
  TrackDefinition,
  TrackValidationError,
  TurnOrderMode,
  WsServerFrame,
} from '../shared/protocol';
import { triggerJsonDownload } from '../shared/download';
import { QrCodeSvg } from '../shared/QrCodeSvg';
import {
  formatAbandonReason,
  formatAngleLabel,
  formatDirectionShort,
  formatGear,
  formatRepairTrackName,
  formatTireName,
  formatTireShort,
  formatWeatherName,
  formatWearValue,
  getOutcomeMeta,
} from '../shared/raceMeta';
import { TransferQrModal } from '../host/TransferQrModal';
import {
  TrackBoardSvg,
  type BoardCarRender,
  type BoardCarStatus,
  type BoardIntentPreview,
} from './TrackBoardSvg';

export interface BoardAppProps {
  client?: CockpitClient;
  wsUrl?: string;
  webSocketFactory?: (url: string) => WebSocket;
  onUiReload?: () => void;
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

function mapBoardCarStatus(status: CarStatus): BoardCarStatus {
  switch (status) {
    case 'oil_spin':
      return 'oil_spin';
    case 'gravel':
      return 'gravel';
    case 'pit':
    case 'pit_stopped':
      return 'pit';
    case 'abandoned':
      return 'abandoned';
    case 'grid':
      return 'grid';
    default:
      return 'racing';
  }
}

function summarizeIntentText(intent: IntentFrame | null): string | null {
  if (!intent?.actionId || !intent.preview) return null;
  const p = intent.preview;
  if (p.type === 'move' && p.gear !== undefined) {
    const om = getOutcomeMeta(p.outcome, p.causesAbandonment);
    const brakeStr = p.useBrake ? '+F' : '';
    const angleStr = p.relativeAngleDeg !== undefined ? ` ${formatAngleLabel(p.relativeAngleDeg)}` : '';
    const outcomeStr = p.triggersRestart && !p.causesAbandonment ? 'Nova Larg.' : om.short;
    return `▶ ${formatGear(p.gear)}${brakeStr}${angleStr} → ${outcomeStr}`;
  }
  if (p.type === 'oil_straighten' && p.direction !== undefined) {
    return `🌀 Endireitar → ${formatDirectionShort(p.direction)}`;
  }
  if (p.type === 'gravel_return') {
    const om = getOutcomeMeta(p.outcome, p.causesAbandonment);
    return `🪨 Voltar 1ª → ${om.short}`;
  }
  if (p.type === 'pit_repair' && p.repairTrack) {
    return `🔧 Pit: ${formatRepairTrackName(p.repairTrack)}${p.repairKind === 'slow' ? ' (1/2)' : ''}`;
  }
  if (p.type === 'pit_change_tire' && p.tireType) {
    return `🔄 Pit: ${formatTireName(p.tireType)}`;
  }
  if (p.type === 'pit_request_release') {
    return '🎲 Sinal mecânico (2d6)';
  }
  if (p.type === 'stay_stopped') {
    return '🚧 Permanecer (PM)';
  }
  return null;
}

type BannerTone =
  | 'weather'
  | 'pit'
  | 'lap'
  | 'launch'
  | 'finish'
  | 'undo'
  | 'alert'
  | 'danger'
  | 'restart'
  | 'warn';

type BannerState = { text: string; tone: BannerTone };

function buildEventBanner(events: GameEvent[], room: RoomSnapshot): BannerState | null {
  const pilotName = (id: string) => room.pilots.find((p) => p.id === id)?.name ?? id;

  // Priority scan for major race/host events first (undo, pause/resume, finish, restart, abandonment, incidents, weather).
  for (let i = events.length - 1; i >= 0; i--) {
    const ev = events[i];
    if (ev.type === 'undo_applied') {
      return {
        text: ev.reason
          ? `↩️ Anfitrião acionou Desfazer: ${ev.reason}`
          : '↩️ Anfitrião acionou Desfazer — última jogada revertida.',
        tone: 'undo',
      };
    }
    if (ev.type === 'pilot_abandoned') {
      const pilot = room.pilots.find((p) => p.id === ev.pilotId);
      const name = pilot?.name ?? ev.pilotId;
      return {
        text: `🚫 ${name} declarou Abandono e foi removido da Pista.`,
        tone: 'alert',
      };
    }
    if (ev.type === 'race_paused') {
      return { text: '⏸️ Corrida Pausada pelo Anfitrião', tone: 'undo' };
    }
    if (ev.type === 'race_resumed') {
      return { text: '▶ Corrida retomada pelo Anfitrião', tone: 'launch' };
    }
    if (ev.type === 'save_loaded') {
      return {
        text:
          ev.phase === 'finished'
            ? `📂 Partida encerrada carregada (${ev.trackName}) — modo somente leitura`
            : `📂 Arquivo de Partida carregado (${ev.trackName}) — Retomada de Assentos`,
        tone: 'weather',
      };
    }
    if (ev.type === 'seat_claimed') {
      return {
        text: `✅ ${pilotName(ev.pilotId)} reivindicou seu assento`,
        tone: 'launch',
      };
    }
    if (ev.type === 'seat_released') {
      return {
        text: `🔓 Assento de ${pilotName(ev.pilotId)} desvinculado pelo Anfitrião`,
        tone: 'warn',
      };
    }
    if (ev.type === 'race_finished') {
      const winner = ev.standings[0];
      return {
        text: winner
          ? `🏁 Bandeirada Final! Vitória de ${winner.name}!`
          : '🏁 Bandeirada Final!',
        tone: 'finish',
      };
    }
    if (ev.type === 'restart_triggered') {
      const name = pilotName(ev.pilotId);
      return {
        text: ev.causadorAbandoned
          ? `🚨 Nova Largada #${ev.restartCount}! ${name} sofreu Abandono (sem Carro Reserva)`
          : `🚨 Nova Largada #${ev.restartCount}! Colisão de ${name} (Carro Reserva consumido)`,
        tone: 'restart',
      };
    }
  }

  for (let i = events.length - 1; i >= 0; i--) {
    const ev = events[i];
    if (ev.type === 'car_abandoned') {
      return {
        text: `⛔ Abandono: ${pilotName(ev.pilotId)} (${formatAbandonReason(ev.reason)})`,
        tone: 'danger',
      };
    }
    if (ev.type === 'collision') {
      const band = ev.highSpeed ? 'Alta' : 'Baixa';
      return {
        text: `💥 Colisão (${band}): ${pilotName(ev.pilotId)} atingiu ${pilotName(ev.targetPilotId)}`,
        tone: 'danger',
      };
    }
    if (ev.type === 'gravel_trap') {
      const band = ev.highSpeed ? 'Alta' : 'Baixa';
      return {
        text: `🪨 ${pilotName(ev.pilotId)} atolou na Brita (${band})`,
        tone: 'danger',
      };
    }
    if (ev.type === 'oil_spin') {
      return {
        text: `🌀 ${pilotName(ev.pilotId)} sofreu Derrapagem na Mancha de Óleo`,
        tone: 'warn',
      };
    }
    if (ev.type === 'weather_routine') {
      const icon = ev.weather === 'rain' ? '🌧️' : '☀️';
      const lapSuffix = !ev.initial ? ` (Volta ${ev.triggerLap})` : '';
      return {
        text: `${icon} Rotina Meteorológica: ${formatWeatherName(ev.weather).toUpperCase()} · Ponto #${ev.activeWeatherPoint}${lapSuffix}`,
        tone: 'weather',
      };
    }
    if (ev.type === 'pit_action') {
      const name = pilotName(ev.pilotId);
      if (ev.pitAction === 'entered_pit_stop') {
        return {
          text: `🔧 Pit-Stop: ${name} parou em PM nos Boxes`,
          tone: 'pit',
        };
      }
      if (ev.pitAction === 'pit_repair' && ev.repairTrack) {
        const trk = formatRepairTrackName(ev.repairTrack);
        const after =
          ev.wearAfter !== undefined ? formatWearValue(ev.repairTrack, ev.wearAfter) : '0';
        const tireStr = ev.tireType ? ` · ${formatTireName(ev.tireType)}` : '';
        return {
          text: `🔧 Pit-Stop: ${name} reparou ${trk} (→ ${after})${tireStr}`,
          tone: 'pit',
        };
      }
      if (ev.pitAction === 'pit_change_tire' && ev.tireType) {
        return {
          text: `🔄 Pit-Stop: ${name} trocou para ${formatTireName(ev.tireType)}`,
          tone: 'pit',
        };
      }
      if (ev.pitAction === 'pit_request_release') {
        const diceStr = ev.dice && ev.dice.length === 2 ? ` (${ev.dice[0]}+${ev.dice[1]})` : '';
        if (ev.released) {
          return {
            text: `🟢 Pit-Stop: ${name} liberado pelo mecânico${diceStr} em 1ª!`,
            tone: 'pit',
          };
        }
        return {
          text:
            ev.reason === 'pit_blocked'
              ? `🚧 Pit-Stop: ${name} com saídas bloqueadas${diceStr} — permanece em PM`
              : `🎲 Pit-Stop: ${name} tirou dobradinha${diceStr} — permanece em PM`,
          tone: 'pit',
        };
      }
    }
    if (ev.type === 'lap_completed') {
      const name = pilotName(ev.pilotId);
      return {
        text: ev.finishedRace
          ? `🏁 ${name} cruzou a Linha de Chegada!`
          : `🔵 ${name} completou a volta ${ev.lap}/${ev.totalLaps}`,
        tone: 'lap',
      };
    }
    if (ev.type === 'launch_rolled') {
      const name = pilotName(ev.pilotId);
      return {
        text: ev.launched
          ? `🟢 ${name} largou (${ev.dice[0]}+${ev.dice[1]}=${ev.sum}) em 1ª!`
          : `🟡 ${name} atrasou na largada (${ev.dice[0]}+${ev.dice[1]}=${ev.sum}, PM)`,
        tone: 'launch',
      };
    }
  }
  return null;
}

export function BoardApp({
  client: providedClient,
  wsUrl,
  webSocketFactory,
  onUiReload,
}: BoardAppProps) {
  const client = useMemo(() => providedClient ?? new CockpitClient(), [providedClient]);
  const triggerUiReload = useCallback(() => {
    if (onUiReload) {
      onUiReload();
    } else {
      window.location.reload();
    }
  }, [onUiReload]);

  const [info, setInfo] = useState<ServerInfo | null>(null);
  const [room, setRoom] = useState<RoomSnapshot | null>(null);
  const [track, setTrack] = useState<TrackDefinition | null>(null);
  const [loadedTrackHash, setLoadedTrackHash] = useState<string>('');
  const [connState, setConnState] = useState<ConnectionState>('connecting');
  const [hostOpen, setHostOpen] = useState(false);
  const [lobbyOverlayMinimized, setLobbyOverlayMinimized] = useState(false);
  const [draftSettings, setDraftSettings] = useState<RoomSettings | null>(null);
  const [hostTracks, setHostTracks] = useState<HostTracksResponse | null>(null);
  const [hostExtras, setHostExtras] = useState<HostExtras>({ canUndo: false, undoDepth: 0 });
  const [autosaveStatus, setAutosaveStatus] = useState<AutosaveStatus | null>(null);
  const [networkInfo, setNetworkInfo] = useState<HostNetworkResponse | null>(null);
  const [connectHelpOpen, setConnectHelpOpen] = useState(false);
  const [integrityWarning, setIntegrityWarning] = useState<string | null>(null);
  const [hostBusy, setHostBusy] = useState(false);
  const [hostFeedback, setHostFeedback] = useState<string | null>(null);
  const [hostError, setHostError] = useState<string | null>(null);
  const [uploadErrors, setUploadErrors] = useState<TrackValidationError[]>([]);
  const [transferModal, setTransferModal] = useState<HostTransferResponse | null>(null);
  const [ribbonConfirm, setRibbonConfirm] = useState<
    | null
    | { kind: 'finish_early' }
    | { kind: 'cancel' }
    | { kind: 'reset' }
    | { kind: 'abandon'; pilotId: string; pilotName: string }
    | { kind: 'load_save'; filename: string; rawJson: string }
    | { kind: 'shutdown' }
  >(null);
  const [shutdownMsg, setShutdownMsg] = useState<string | null>(null);
  const [activeIntent, setActiveIntent] = useState<IntentFrame | null>(null);
  const [eventBanner, setEventBanner] = useState<BannerState | null>(null);

  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const saveFileInputRef = useRef<HTMLInputElement | null>(null);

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

  // Fetch autosave status on localhost boot so Lobby can immediately offer crash recovery.
  useEffect(() => {
    if (!isHost) return;
    void client
      .fetchHostAutosave()
      .then((st) => setAutosaveStatus(st))
      .catch(() => {});
  }, [client, isHost]);

  // Fetch host track catalog, undo status, and network info when host opens ribbon.
  useEffect(() => {
    if (isHost && hostOpen) {
      void loadHostTracks();
      void client
        .fetchHostStatus()
        .then((st) => {
          setHostExtras(st);
          if (st.autosave) setAutosaveStatus(st.autosave);
        })
        .catch(() => {});
      void client
        .fetchHostNetwork()
        .then((net) => {
          if (net && Array.isArray(net.candidates)) setNetworkInfo(net);
        })
        .catch(() => {});
    }
  }, [client, hostOpen, isHost, loadHostTracks]);

  useEffect(() => {
    const socket = new CockpitSocket({
      url: wsUrl,
      auth: isHost ? { type: 'host' } : { type: 'anonymous' },
      webSocketFactory,
      onConnectionChange: setConnState,
      onFrame: (frame: WsServerFrame) => {
        if (frame.type === 'snapshot') {
          setRoom(frame.room);
          setDraftSettings((prev) => prev ?? frame.room.settings);
          setActiveIntent(null);
          if (frame.host) {
            setHostExtras(frame.host);
            if (frame.host.autosave) setAutosaveStatus(frame.host.autosave);
          }
        } else if (frame.type === 'state_update') {
          setRoom(frame.room);
          setDraftSettings((prev) => prev ?? frame.room.settings);
          setActiveIntent(null);
          if (frame.host) {
            setHostExtras(frame.host);
            if (frame.host.autosave) setAutosaveStatus(frame.host.autosave);
          }
          const nextBanner = buildEventBanner(frame.events, frame.room);
          if (nextBanner) {
            setEventBanner(nextBanner);
          }
        } else if (frame.type === 'intent') {
          setActiveIntent(frame.actionId ? frame : null);
        } else if (frame.type === 'presence') {
          setRoom((curr) =>
            curr ? applyPresenceUpdate(curr, frame.pilotId, frame.connected) : curr,
          );
        } else if (frame.type === 'ui_changed') {
          if (frame.slots.board !== 'official') {
            triggerUiReload();
          }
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
          if (isHost) {
            void client
              .fetchHostNetwork()
              .then((net) => {
                if (net && Array.isArray(net.candidates)) setNetworkInfo(net);
              })
              .catch(() => {});
          }
        } else if (frame.type === 'shutdown') {
          setShutdownMsg(frame.message);
        }
      },
    });
    socket.connect();
    return () => socket.disconnect();
  }, [isHost, triggerUiReload, webSocketFactory, wsUrl]);

  useEffect(() => {
    if (room) {
      setDraftSettings(room.settings);
    }
  }, [room?.seq]);

  const playUrl = info?.playUrl ?? '';
  const totalLaps = room?.settings.totalLaps ?? 7;
  const race = room?.race ?? null;
  const leaderLap = race?.leaderLap ?? 0;

  // Render live race cars when race is active, or Lobby pilots parked on starting grid slots 1..N.
  const boardCars = useMemo<BoardCarRender[]>(() => {
    if (!track || !room) return [];
    if (race) {
      return race.cars.map((car) => ({
        id: car.pilotId,
        name: car.name,
        color: car.color,
        position: car.position,
        q: car.q,
        r: car.r,
        direction: car.direction,
        gear: car.gear,
        status: mapBoardCarStatus(car.status),
        gravelDir: car.gravelDir,
        isActiveTurn: race.phase === 'racing' && race.activePilotId === car.pilotId,
      }));
    }
    if (room.phase !== 'lobby') return [];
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
  }, [race, room, track]);

  const intentPreview = useMemo<BoardIntentPreview | null>(() => {
    if (!race || !activeIntent?.actionId || !activeIntent.preview) return null;
    const p = activeIntent.preview;
    if (!p.from || p.direction === undefined) {
      return null;
    }
    const car = race.cars.find((c) => c.pilotId === activeIntent.pilotId);
    if (!car) return null;
    const path = p.path && p.path.length > 0 ? p.path : p.destination ? [p.destination] : [];
    if (path.length === 0) return null;
    if (p.type === 'move' && p.gear !== undefined) {
      const om = getOutcomeMeta(p.outcome, p.causesAbandonment);
      const labelOutcome = p.triggersRestart && !p.causesAbandonment ? 'Nova Larg.' : om.short;
      return {
        carColor: car.color,
        from: p.from,
        path,
        direction: p.direction,
        label: `${formatGear(p.gear)}${p.useBrake ? '+F' : ''} · ${labelOutcome}`,
        tone: p.triggersRestart ? 'danger' : om.tone,
        gravelExitTo: p.gravelExitTo,
      };
    }
    if (p.type === 'gravel_return') {
      const om = getOutcomeMeta(p.outcome, p.causesAbandonment);
      return {
        carColor: car.color,
        from: p.from,
        path,
        direction: p.direction,
        label: `1ª · ${om.short}`,
        tone: om.tone,
      };
    }
    if (p.type === 'pit_request_release') {
      const om = getOutcomeMeta(p.outcome, p.causesAbandonment);
      return {
        carColor: car.color,
        from: p.from,
        path,
        direction: p.direction,
        label: `1ª · ${om.short}`,
        tone: 'pit',
      };
    }
    if (p.type === 'oil_straighten') {
      return {
        carColor: car.color,
        from: p.from,
        path,
        direction: p.direction,
        label: `PM · ${formatDirectionShort(p.direction)}`,
        tone: 'warn',
      };
    }
    return null;
  }, [activeIntent, race]);

  async function handleStartRace() {
    setHostBusy(true);
    setHostError(null);
    setHostFeedback(null);
    try {
      const snap = await client.startHostRace();
      setRoom(snap);
      setHostOpen(false);
    } catch (err) {
      setHostError(
        err instanceof ApiError ? err.message : 'Não foi possível iniciar a corrida.',
      );
    } finally {
      setHostBusy(false);
    }
  }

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

  async function runHostOp(fn: () => Promise<void>, successMsg?: string) {
    setHostBusy(true);
    setHostError(null);
    setHostFeedback(null);
    setUploadErrors([]);
    try {
      await fn();
      if (successMsg) setHostFeedback(successMsg);
    } catch (err) {
      if (err instanceof ApiError) {
        setHostError(err.message);
        setUploadErrors(extractValidationErrors(err.details));
      } else {
        setHostError('Não foi possível executar o comando do Anfitrião.');
      }
    } finally {
      setHostBusy(false);
    }
  }

  async function handleExportSave() {
    await runHostOp(async () => {
      const { blob, filename } = await client.exportHostSave();
      triggerJsonDownload(blob, filename);
    }, 'Arquivo de Partida exportado.');
  }

  async function performLoadSave(rawJson: string) {
    setIntegrityWarning(null);
    await runHostOp(async () => {
      const res = await client.loadHostSave(rawJson);
      setRoom(res.room);
      setDraftSettings(res.room.settings);
      if (res.integrity.warning) {
        setIntegrityWarning(res.integrity.warning);
      }
      await loadActiveTrack();
      const as = await client.fetchHostAutosave().catch(() => null);
      if (as) setAutosaveStatus(as);
    }, 'Arquivo de Partida carregado com sucesso.');
  }

  async function handleSelectSaveFile(e: React.ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0];
    if (!file) return;
    const text = await file.text();
    if (saveFileInputRef.current) saveFileInputRef.current.value = '';
    const hasActiveRace =
      room !== null &&
      (room.phase === 'starting' ||
        room.phase === 'racing' ||
        room.phase === 'paused' ||
        room.phase === 'seat_claim');
    if (hasActiveRace) {
      setRibbonConfirm({ kind: 'load_save', filename: file.name, rawJson: text });
      return;
    }
    await performLoadSave(text);
  }

  async function handleResumeAutosave() {
    setIntegrityWarning(null);
    await runHostOp(async () => {
      const res = await client.resumeHostAutosave();
      setRoom(res.room);
      setDraftSettings(res.room.settings);
      if (res.integrity.warning) {
        setIntegrityWarning(res.integrity.warning);
      }
      await loadActiveTrack();
    }, 'Última corrida interrompida carregada para Retomada de Assentos.');
  }

  async function handleDiscardAutosave() {
    await runHostOp(async () => {
      const st = await client.discardHostAutosave();
      setAutosaveStatus(st);
    }, 'Auto-save descartado.');
  }

  const isRaceActive = room?.phase === 'starting' || room?.phase === 'racing' || room?.phase === 'paused';
  const activeSeatCars = useMemo(
    () => (race ? race.cars.filter((c) => c.status !== 'finished' && c.status !== 'abandoned') : []),
    [race],
  );
  const claimedActiveSeatCount = useMemo(() => {
    if (!room) return 0;
    return activeSeatCars.filter((c) => room.pilots.find((p) => p.id === c.pilotId)?.seatClaimed)
      .length;
  }, [activeSeatCars, room]);
  const allActiveSeatsClaimed =
    activeSeatCars.length > 0 && claimedActiveSeatCount === activeSeatCars.length;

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
                data-lap-cell={i}
                data-current={i === leaderLap ? 'true' : 'false'}
                className={`inline-flex h-5 w-5 items-center justify-center rounded text-[11px] font-bold ${
                  i === leaderLap
                    ? 'bg-yellow-400 text-slate-950 ring-1 ring-white'
                    : i < leaderLap
                      ? 'bg-blue-700/80 text-white'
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
            {race && race.weather.currentWeather ? (
              <>
                <span className="font-black text-white">
                  {race.weather.currentWeather === 'rain' ? '🌧️ CHUVA' : '☀️ SOL'}
                </span>
                {race.weather.activeWeatherPoint > 0 && (
                  <span className="font-mono-tabular font-black text-yellow-300">
                    Ponto #{race.weather.activeWeatherPoint}
                  </span>
                )}
                <span className="font-mono-tabular text-[11px] text-sky-200">
                  {race.weather.sunPct}%/{race.weather.rainPct}%
                </span>
              </>
            ) : race ? (
              <>
                <span className="font-mono-tabular font-bold text-amber-300">
                  ☀️ {race.weather.sunPct}%
                </span>
                <span className="text-slate-400">/</span>
                <span className="font-mono-tabular font-bold text-sky-300">
                  🌧️ {race.weather.rainPct}%
                </span>
              </>
            ) : (
              <>
                <span className="font-bold text-amber-300">
                  ☀️ {room?.settings.weatherDeck.sun ?? 6}
                </span>
                <span className="text-slate-400">/</span>
                <span className="font-bold text-sky-300">
                  🌧️ {room?.settings.weatherDeck.rain ?? 6}
                </span>
              </>
            )}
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
            {/* Ações rápidas durante a corrida ou pós-corrida */}
            {room && room.phase !== 'lobby' && (
              <div className="flex flex-col gap-2.5 border-b border-slate-700/70 pb-3">
                <div className="flex flex-wrap items-center gap-2">
                  {isRaceActive && (
                    <>
                      {room.phase === 'paused' ? (
                        <button
                          type="button"
                          disabled={hostBusy}
                          onClick={() =>
                            void runHostOp(async () => {
                              const snap = await client.resumeHostRace();
                              setRoom(snap);
                            }, 'Corrida retomada.')
                          }
                          className="rounded-md bg-emerald-600 px-3 py-1.5 text-xs font-black text-white hover:bg-emerald-500"
                        >
                          ▶ Retomar Corrida
                        </button>
                      ) : (
                        <button
                          type="button"
                          disabled={hostBusy}
                          onClick={() =>
                            void runHostOp(async () => {
                              const snap = await client.pauseHostRace();
                              setRoom(snap);
                            }, 'Corrida Pausada.')
                          }
                          className="rounded-md bg-amber-600 px-3 py-1.5 text-xs font-black text-white hover:bg-amber-500"
                        >
                          ⏸️ Pausar Corrida
                        </button>
                      )}

                      <button
                        type="button"
                        disabled={hostBusy || !hostExtras.canUndo}
                        onClick={() =>
                          void runHostOp(async () => {
                            const res = await client.undoHostAction();
                            setRoom(res.room);
                            const nextBanner = buildEventBanner(res.events, res.room);
                            if (nextBanner) setEventBanner(nextBanner);
                            const st = await client.fetchHostStatus().catch(() => null);
                            if (st) setHostExtras(st);
                          }, 'Desfazer aplicado.')
                        }
                        className="rounded-md border border-amber-400/60 bg-amber-950/60 px-3 py-1.5 text-xs font-bold text-amber-100 hover:bg-amber-900/70 disabled:cursor-not-allowed disabled:opacity-45"
                      >
                        ↩️ Desfazer ({hostExtras.undoDepth})
                      </button>

                      <button
                        type="button"
                        disabled={hostBusy}
                        onClick={() => setRibbonConfirm({ kind: 'finish_early' })}
                        className="rounded-md border border-sky-400/50 bg-sky-950/60 px-2.5 py-1.5 text-xs font-bold text-sky-100 hover:bg-sky-900/70"
                      >
                        Encerrar antecipadamente
                      </button>

                      <button
                        type="button"
                        disabled={hostBusy}
                        onClick={() => setRibbonConfirm({ kind: 'cancel' })}
                        className="rounded-md border border-red-500/50 bg-red-950/60 px-2.5 py-1.5 text-xs font-bold text-red-200 hover:bg-red-900/70"
                      >
                        Cancelar para o Lobby
                      </button>
                    </>
                  )}

                  {room.phase === 'finished' && (
                    <>
                      <button
                        type="button"
                        disabled={hostBusy}
                        onClick={() =>
                          void runHostOp(async () => {
                            const res = await client.newHostRaceSameGroup();
                            setRoom(res.room);
                            setHostExtras({ canUndo: false, undoDepth: 0 });
                          }, 'Nova Corrida (mesmo grupo) pronta no Lobby.')
                        }
                        className="rounded-md bg-emerald-600 px-3 py-1.5 text-xs font-black text-white hover:bg-emerald-500"
                      >
                        Nova Corrida (mesmo grupo)
                      </button>
                      <button
                        type="button"
                        disabled={hostBusy}
                        onClick={() => setRibbonConfirm({ kind: 'reset' })}
                        className="rounded-md border border-red-500/50 bg-red-950/60 px-3 py-1.5 text-xs font-bold text-red-200 hover:bg-red-900/70"
                      >
                        Resetar Sala
                      </button>
                    </>
                  )}

                  <button
                    type="button"
                    disabled={hostBusy}
                    onClick={() => void handleExportSave()}
                    className="rounded-md border border-sky-400/60 bg-sky-950/70 px-3 py-1.5 text-xs font-bold text-sky-100 hover:bg-sky-900"
                  >
                    💾 Exportar Arquivo de Partida
                  </button>

                  <label className="inline-flex cursor-pointer items-center rounded-md border border-slate-500 bg-slate-800 px-3 py-1.5 text-xs font-bold text-slate-100 hover:bg-slate-700">
                    <span>📂 Carregar Arquivo de Partida</span>
                    <input
                      ref={saveFileInputRef}
                      type="file"
                      accept=".json,.save.json,application/json"
                      aria-label="Carregar Arquivo de Partida"
                      disabled={hostBusy}
                      onChange={(e) => void handleSelectSaveFile(e)}
                      className="sr-only"
                    />
                  </label>

                  <a
                    href="/host"
                    className="ml-auto text-xs font-semibold text-sky-300 underline hover:text-sky-200"
                  >
                    Abrir tela dedicada do Anfitrião
                  </a>
                  <button
                    type="button"
                    disabled={hostBusy || Boolean(shutdownMsg)}
                    onClick={() => setRibbonConfirm({ kind: 'shutdown' })}
                    className="rounded-md border border-red-500/60 bg-red-950/70 px-2.5 py-1.5 text-xs font-bold text-red-200 hover:bg-red-900/80"
                  >
                    ⏻ Encerrar aplicativo
                  </button>
                </div>

                {ribbonConfirm && (
                  <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-400/70 bg-amber-950/75 px-3 py-2 text-xs text-amber-100">
                    <span className="font-bold">
                      {ribbonConfirm.kind === 'finish_early' && 'Confirmar encerramento antecipado (A-15)?'}
                      {ribbonConfirm.kind === 'cancel' && 'Confirmar cancelamento e retorno ao Lobby?'}
                      {ribbonConfirm.kind === 'reset' && 'Confirmar reset total da Sala (desconecta todos)?'}
                      {ribbonConfirm.kind === 'abandon' &&
                        `Declarar Abandono manual para ${ribbonConfirm.pilotName}?`}
                      {ribbonConfirm.kind === 'load_save' &&
                        `Substituir a corrida ativa carregando "${ribbonConfirm.filename}"? Todos os celulares irão para Retomada de Assentos.`}
                      {ribbonConfirm.kind === 'shutdown' &&
                        (isRaceActive || room?.phase === 'seat_claim'
                          ? 'Encerrar o Cockpit Digital agora? O auto-save atômico será concluído automaticamente e todas as telas serão avisadas. Você também pode exportar o Arquivo de Partida antes.'
                          : 'Encerrar o Cockpit Digital? Todas as telas conectadas serão avisadas.')}
                    </span>
                    <div className="flex flex-wrap items-center gap-2">
                      {ribbonConfirm.kind === 'shutdown' && (isRaceActive || room?.phase === 'seat_claim') && (
                        <button
                          type="button"
                          disabled={hostBusy}
                          onClick={() => void handleExportSave()}
                          className="rounded border border-sky-400/70 bg-sky-900/80 px-2.5 py-1 text-[11px] font-black text-sky-100 hover:bg-sky-800"
                        >
                          💾 Exportar Arquivo de Partida
                        </button>
                      )}
                      <button
                        type="button"
                        onClick={() => setRibbonConfirm(null)}
                        className="rounded border border-slate-500 bg-slate-800 px-2.5 py-1 text-[11px] font-bold text-slate-200"
                      >
                        Voltar
                      </button>
                      <button
                        type="button"
                        disabled={hostBusy}
                        onClick={() => {
                          const c = ribbonConfirm;
                          setRibbonConfirm(null);
                          if (c.kind === 'finish_early') {
                            void runHostOp(async () => {
                              const res = await client.finishHostRaceEarly();
                              setRoom(res.room);
                            }, 'Corrida encerrada antecipadamente.');
                          } else if (c.kind === 'cancel') {
                            void runHostOp(async () => {
                              const res = await client.cancelHostRace();
                              setRoom(res.room);
                              setHostExtras({ canUndo: false, undoDepth: 0 });
                            }, 'Corrida cancelada.');
                          } else if (c.kind === 'reset') {
                            void runHostOp(async () => {
                              const res = await client.resetHostRoom();
                              setRoom(res.room);
                              setHostExtras({ canUndo: false, undoDepth: 0 });
                            }, 'Sala resetada.');
                          } else if (c.kind === 'abandon') {
                            void runHostOp(async () => {
                              const res = await client.abandonHostPilot(c.pilotId);
                              setRoom(res.room);
                            }, `Abandono manual declarado para ${c.pilotName}.`);
                          } else if (c.kind === 'load_save') {
                            void performLoadSave(c.rawJson);
                          } else if (c.kind === 'shutdown') {
                            void runHostOp(async () => {
                              const res = await client.shutdownHostApp();
                              setShutdownMsg(res.message);
                            });
                          }
                        }}
                        className="rounded bg-red-600 px-2.5 py-1 text-[11px] font-black text-white hover:bg-red-500"
                      >
                        {ribbonConfirm.kind === 'load_save'
                          ? 'Confirmar Carregamento'
                          : ribbonConfirm.kind === 'shutdown'
                            ? 'Confirmar Encerramento'
                            : 'Confirmar'}
                      </button>
                    </div>
                  </div>
                )}

                {/* Ações por Piloto (Transferir QR / Abandono manual) */}
                {isRaceActive && room.pilots.length > 0 && (
                  <div className="flex flex-wrap items-center gap-2">
                    {room.pilots.map((pilot) => {
                      const spec = getCarColorSpec(pilot.color);
                      const car = race?.cars.find((c) => c.pilotId === pilot.id);
                      const activeCar =
                        car !== undefined && car.status !== 'abandoned' && car.status !== 'finished';
                      return (
                        <div
                          key={pilot.id}
                          className="flex items-center gap-1.5 rounded-lg border border-slate-700 bg-[#13283a] px-2 py-1 text-[11px]"
                        >
                          <span
                            className="h-2.5 w-2.5 rounded-full border border-white/80"
                            style={{ backgroundColor: spec.hex }}
                          />
                          <span className="font-bold text-white">{pilot.name}</span>
                          <button
                            type="button"
                            disabled={hostBusy}
                            onClick={() =>
                              void runHostOp(async () => {
                                const tr = await client.createHostPilotTransfer(pilot.id);
                                setTransferModal(tr);
                              })
                            }
                            className="rounded border border-sky-400/50 bg-sky-950/70 px-1.5 py-0.5 text-[10px] font-bold text-sky-100 hover:bg-sky-900"
                          >
                            Transferir
                          </button>
                          {activeCar && (
                            <button
                              type="button"
                              disabled={hostBusy}
                              onClick={() =>
                                setRibbonConfirm({
                                  kind: 'abandon',
                                  pilotId: pilot.id,
                                  pilotName: pilot.name,
                                })
                              }
                              className="rounded border border-red-500/50 bg-red-950/60 px-1.5 py-0.5 text-[10px] font-bold text-red-200 hover:bg-red-900/70"
                            >
                              Abandono
                            </button>
                          )}
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>
            )}

            {/* Linha 1: Seleção e Upload de Pista (*.track.json) — visível no Lobby */}
            {(!room || room.phase === 'lobby') && (
            <>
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

              <label className="inline-flex cursor-pointer items-center rounded border border-sky-400/60 bg-sky-950/70 px-2.5 py-1.5 text-xs font-bold text-sky-100 hover:bg-sky-900">
                <span>📂 Carregar Arquivo de Partida</span>
                <input
                  ref={saveFileInputRef}
                  type="file"
                  accept=".json,.save.json,application/json"
                  aria-label="Carregar Arquivo de Partida"
                  disabled={hostBusy}
                  onChange={(e) => void handleSelectSaveFile(e)}
                  className="sr-only"
                />
              </label>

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
            </>
            )}

            {/* Barra compacta de Rede Local (LAN), Diretório de Dados e Encerramento (exclusiva localhost) */}
            {networkInfo && (
              <div className="flex flex-wrap items-center justify-between gap-2 border-t border-slate-700/70 pt-2 text-[11px] text-slate-300">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-semibold text-sky-200">LAN:</span>
                  <select
                    aria-label="Selecionar IP da LAN no Tabuleiro"
                    disabled={hostBusy || Boolean(shutdownMsg)}
                    value={networkInfo.manualOverride ? networkInfo.activeIp : 'auto'}
                    onChange={(e) => {
                      const val = e.target.value;
                      void runHostOp(async () => {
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
                      }, 'IP do QR code atualizado.');
                    }}
                    className="rounded border border-slate-600 bg-slate-900 px-2 py-0.5 text-[11px] text-white"
                  >
                    <option value="auto">Automático ({networkInfo.activeIp || 'offline'})</option>
                    {(networkInfo.candidates ?? []).map((cand) => (
                      <option key={`${cand.ip}-${cand.interfaceName}`} value={cand.ip}>
                        {cand.ip} ({cand.interfaceName})
                      </option>
                    ))}
                  </select>
                  <button
                    type="button"
                    disabled={hostBusy || Boolean(shutdownMsg)}
                    onClick={() =>
                      void runHostOp(async () => {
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
                      }, 'IPs atualizados.')
                    }
                    className="rounded border border-sky-400/50 bg-sky-950/70 px-2 py-0.5 text-[11px] font-bold text-sky-100 hover:bg-sky-900"
                  >
                    Atualizar IPs
                  </button>
                  {networkInfo.vpnDetected && (
                    <span className="rounded bg-amber-500/20 px-1.5 py-0.5 font-semibold text-amber-200">
                      ⚠️ VPN ativa
                    </span>
                  )}
                  {networkInfo.effectiveDataDir && (
                    <span className="font-mono-tabular text-[10px] text-slate-400">
                      Dados: {networkInfo.effectiveDataDir}
                    </span>
                  )}
                </div>
                {(!room || room.phase === 'lobby') && (
                  <button
                    type="button"
                    disabled={hostBusy || Boolean(shutdownMsg)}
                    onClick={() =>
                      void runHostOp(async () => {
                        const res = await client.shutdownHostApp();
                        setShutdownMsg(res.message);
                      })
                    }
                    className="rounded border border-red-500/60 bg-red-950/70 px-2.5 py-1 text-[11px] font-bold text-red-200 hover:bg-red-900/80"
                  >
                    ⏻ Encerrar aplicativo
                  </button>
                )}
              </div>
            )}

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
            {integrityWarning && (
              <div
                role="status"
                className="flex items-center justify-between gap-2 rounded-lg border border-amber-500/60 bg-amber-950/60 px-3 py-2 text-xs text-amber-100"
              >
                <span>⚠️ {integrityWarning}</span>
                <button
                  type="button"
                  onClick={() => setIntegrityWarning(null)}
                  className="rounded px-1.5 py-0.5 text-[10px] font-bold text-amber-200 hover:bg-amber-900"
                >
                  ✕
                </button>
              </div>
            )}
            {autosaveStatus?.storageDegraded && autosaveStatus.storageWarning && (
              <p className="text-xs font-semibold text-amber-300">⚠️ {autosaveStatus.storageWarning}</p>
            )}
            {hostFeedback && (
              <p className="text-xs font-semibold text-emerald-300">{hostFeedback}</p>
            )}

            <nav
              aria-label="Referência rápida do Anfitrião"
              className="flex flex-wrap items-center gap-4 border-t border-slate-700/60 pt-2 text-[11px] text-slate-400"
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
        </section>
      )}

      {/* Palco Principal 16:9 — Tabuleiro SVG Procedural + Overlays de Fase */}
      <main className="relative flex min-h-0 flex-1 items-center justify-center overflow-hidden">
        {/* Renderização SVG 100% Procedural da Pista ativa */}
        <div className="absolute inset-0">
          {track ? (
            <TrackBoardSvg
              track={track}
              cars={boardCars}
              activeWeatherPoint={race?.weather.activeWeatherPoint || null}
              weather={race?.weather.currentWeather === 'rain' ? 'rain' : 'sun'}
              intentPreview={intentPreview}
            />
          ) : (
            <div className="flex h-full w-full items-center justify-center text-sm text-slate-400">
              Carregando traçado da Pista...
            </div>
          )}
        </div>

        {/* Banner flutuante de eventos da corrida */}
        {eventBanner && room && room.phase !== 'lobby' && (
          <div
            role="status"
            data-banner-tone={eventBanner.tone}
            className={`absolute top-3 z-20 rounded-full border-2 px-4 py-1.5 text-xs font-black tracking-wide shadow-xl ${
              eventBanner.tone === 'restart' || eventBanner.tone === 'danger'
                ? 'border-red-500 bg-red-950/95 text-red-100'
                : eventBanner.tone === 'alert'
                  ? 'border-red-400 bg-red-950/95 text-red-100'
                  : eventBanner.tone === 'warn' || eventBanner.tone === 'undo' || eventBanner.tone === 'finish'
                    ? 'border-amber-400 bg-amber-950/95 text-amber-100'
                    : eventBanner.tone === 'weather'
                      ? 'border-sky-400 bg-[#0b253a]/95 text-sky-100'
                      : eventBanner.tone === 'pit'
                        ? 'border-purple-400 bg-purple-950/95 text-purple-100'
                        : 'border-emerald-400 bg-[#09291e]/95 text-emerald-100'
            }`}
          >
            {eventBanner.text}
          </div>
        )}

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
                <QrCodeSvg value={playUrl} />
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
                <div className="space-y-1.5 text-[11px] text-amber-300">
                  <p>
                    Modo offline detectado. A Sala funciona localmente e verifica automaticamente se
                    o Wi-Fi voltar.
                  </p>
                  <a
                    href={playUrl || '/play'}
                    className="inline-block rounded bg-sky-700 px-2.5 py-1 font-bold text-white hover:bg-sky-600"
                  >
                    Testar Painel de Controle localmente
                  </a>
                </div>
              )}
              {isHost && (
                <div className="w-full pt-1 text-left">
                  <button
                    type="button"
                    aria-expanded={connectHelpOpen}
                    onClick={() => setConnectHelpOpen((v) => !v)}
                    className="text-[11px] font-semibold text-sky-300 underline hover:text-sky-200"
                  >
                    {connectHelpOpen ? '▾' : '▸'} Celulares não conseguem conectar?
                  </button>
                  {connectHelpOpen && (
                    <ul className="mt-1.5 list-disc space-y-1 rounded-lg border border-slate-700 bg-slate-950/90 p-2.5 pl-5 text-[10px] text-slate-200">
                      <li>Confirme que todos estão no mesmo Wi-Fi (sem rede de visitantes).</li>
                      <li>Desative VPN temporariamente ou troque o IP em /host.</li>
                      <li>Permita o Cockpit Digital no firewall do sistema operacional.</li>
                    </ul>
                  )}
                </div>
              )}
            </div>

            {/* Coluna Direita: Regras da Sala + Lista de Pilotos */}
            <div className="flex flex-col justify-between gap-4">
              <div>
                {/* Banner de recuperação de auto-save no Lobby (exclusivo localhost) */}
                {isHost && autosaveStatus?.available && autosaveStatus.summary && (
                  <div className="mb-3 flex flex-wrap items-center justify-between gap-2 rounded-xl border-2 border-emerald-400/60 bg-emerald-950/50 px-3 py-2.5 text-xs">
                    <div>
                      <div className="font-black text-emerald-200">
                        💾 Corrida interrompida detectada (auto-save)
                      </div>
                      <div className="mt-0.5 text-emerald-100/90">
                        {autosaveStatus.summary.trackName} · Volta {autosaveStatus.summary.leaderLap}/
                        {autosaveStatus.summary.totalLaps} · {autosaveStatus.summary.activePilotCount}{' '}
                        carro(s) ativo(s)
                      </div>
                    </div>
                    <div className="flex items-center gap-2">
                      <button
                        type="button"
                        disabled={hostBusy}
                        onClick={() => void handleResumeAutosave()}
                        className="rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-black text-white hover:bg-emerald-500"
                      >
                        Retomar última corrida interrompida
                      </button>
                      <button
                        type="button"
                        disabled={hostBusy}
                        onClick={() => void handleDiscardAutosave()}
                        className="rounded-lg border border-slate-500 bg-slate-800 px-2.5 py-1.5 text-[11px] font-bold text-slate-200 hover:bg-slate-700"
                      >
                        Descartar
                      </button>
                    </div>
                  </div>
                )}

                {isHost && autosaveStatus?.corrupt && (
                  <div
                    role="alert"
                    className="mb-3 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-amber-400/70 bg-amber-950/60 px-3 py-2 text-xs text-amber-100"
                  >
                    <span>⚠️ {autosaveStatus.corruptError ?? 'Auto-save corrompido detectado.'}</span>
                    <button
                      type="button"
                      disabled={hostBusy}
                      onClick={() => void handleDiscardAutosave()}
                      className="rounded border border-amber-400/60 bg-amber-900/70 px-2.5 py-1 text-[11px] font-bold text-amber-100 hover:bg-amber-800"
                    >
                      Descartar auto-save corrompido
                    </button>
                  </div>
                )}

                <div className="flex flex-wrap items-center justify-between gap-2">
                  <h1 className="text-lg font-black tracking-tight text-white">
                    Aguardando Pilotos (1 a 6)
                  </h1>
                  <div className="flex items-center gap-2">
                    <span className="font-mono-tabular rounded bg-slate-800 px-2 py-0.5 text-xs text-slate-300">
                      {shutdownMsg
                        ? 'Encerrado'
                        : connState === 'connected'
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

              <div className="flex flex-wrap items-center justify-between gap-3 border-t border-slate-700/70 pt-2.5">
                <nav
                  aria-label="Links de referência"
                  className="flex flex-wrap items-center gap-4 text-xs text-slate-400"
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

                {isHost && (
                  <button
                    type="button"
                    disabled={hostBusy || !room || room.pilots.length < 1}
                    onClick={() => void handleStartRace()}
                    className="rounded-lg bg-emerald-600 px-4 py-2 text-xs font-black tracking-wide text-white shadow-lg hover:bg-emerald-500 disabled:cursor-not-allowed disabled:opacity-45"
                  >
                    🏁 Iniciar Corrida
                  </button>
                )}
              </div>
            </div>
          </div>
        )}

        {/* Cartão Central de Largada (Escolha Pública de Pneus / Rolagem 2d6) */}
        {room && race && room.phase === 'starting' && (
          <div className="relative z-10 mx-4 w-full max-w-2xl rounded-2xl border-2 border-sky-400/60 bg-[#0d2233]/94 p-5 shadow-2xl backdrop-blur-sm">
            <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-700 pb-3">
              <div>
                <span
                  className={`rounded-full px-2.5 py-0.5 text-[10px] font-black tracking-wider uppercase ${
                    race.restartCount > 0
                      ? 'bg-red-500/25 text-red-200'
                      : 'bg-amber-500/20 text-amber-300'
                  }`}
                >
                  {race.restartCount > 0
                    ? `Nova Largada #${race.restartCount} (A-06)`
                    : 'Largada Oficial F-1'}
                </span>
                <h1 className="mt-1 text-lg font-black text-white">
                  {race.subphase === 'tire_selection'
                    ? 'Escolha Pública de Pneus (Ordem do Grid)'
                    : race.restartCount > 0
                      ? `Nova Largada #${race.restartCount} · Semáforo (Rolagem 2d6)`
                      : 'Semáforo de Largada (Rolagem 2d6)'}
                </h1>
              </div>
              <div className="rounded-lg border border-sky-400/50 bg-[#091826] px-3 py-1.5 text-right text-xs">
                <div className="text-[10px] font-bold text-sky-300 uppercase">
                  10 Cartas em Jogo
                </div>
                <div className="font-mono-tabular font-black text-white">
                  ☀️ {race.weather.sunPct}% Sol · 🌧️ {race.weather.rainPct}% Chuva
                </div>
              </div>
            </div>

            {race.subphase === 'start_rolls' && race.weather.currentWeather && (
              <div className="mt-3 flex items-center justify-between rounded-xl border border-sky-500/50 bg-sky-950/50 px-3.5 py-2 text-xs">
                <span className="font-black text-white">
                  1ª Rotina Meteorológica:{' '}
                  {race.weather.currentWeather === 'rain' ? '🌧️ CHUVA' : '☀️ SOL'}
                </span>
                <span className="font-mono-tabular font-bold text-yellow-300">
                  1º Ponto Meteorológico: #{race.weather.activeWeatherPoint}
                </span>
              </div>
            )}

            <ul className="mt-3 grid grid-cols-1 gap-2 sm:grid-cols-2">
              {race.cars.map((car) => {
                const spec = getCarColorSpec(car.color);
                const isTurn = car.pilotId === race.activePilotId;
                const roll = car.lastLaunchRoll;
                const rollSum = roll && roll.length === 2 ? roll[0] + roll[1] : null;
                return (
                  <li
                    key={car.pilotId}
                    className={`flex items-center justify-between rounded-xl border px-3 py-2 text-xs ${
                      isTurn
                        ? 'border-yellow-400 bg-yellow-950/35 shadow-md'
                        : 'border-slate-700 bg-[#13283a]'
                    }`}
                  >
                    <div className="flex items-center gap-2">
                      <span className="font-mono-tabular text-sm font-black text-yellow-300">
                        #{car.gridPosition}
                      </span>
                      <span
                        className="h-3.5 w-3.5 rounded-full border border-white/80"
                        style={{ backgroundColor: spec.hex }}
                      />
                      <span className="font-bold text-white">{car.name}</span>
                    </div>
                    <div className="font-mono-tabular text-right font-bold">
                      {car.status === 'abandoned' ? (
                        <span className="text-red-300">Abandono · vaga vazia</span>
                      ) : race.subphase === 'tire_selection' ? (
                        car.tireType ? (
                          <span className="text-sky-200">
                            {car.tireType === 'slick' ? '☀️ Slick' : '🌧️ Biscoito'}
                          </span>
                        ) : isTurn ? (
                          <span className="text-yellow-300">Escolhendo…</span>
                        ) : (
                          <span className="text-slate-400">Aguardando</span>
                        )
                      ) : roll && rollSum !== null ? (
                        <span className={rollSum > 5 ? 'text-emerald-300' : 'text-amber-300'}>
                          🎲 {roll[0]}+{roll[1]}={rollSum} ({rollSum > 5 ? '1ª' : 'PM'})
                        </span>
                      ) : isTurn ? (
                        <span className="text-yellow-300">Rolando 2d6…</span>
                      ) : (
                        <span className="text-slate-400">Aguardando</span>
                      )}
                    </div>
                  </li>
                );
              })}
            </ul>
          </div>
        )}

        {/* Cartão Central de Retomada de Assentos (Arquivo de Partida / Auto-save) */}
        {room && race && room.phase === 'seat_claim' && (
          <div className="relative z-10 mx-4 grid max-h-[calc(100%-24px)] w-full max-w-4xl grid-cols-1 gap-5 overflow-y-auto rounded-2xl border-2 border-sky-400/70 bg-[#0d2233]/95 p-5 shadow-2xl backdrop-blur-sm md:grid-cols-[210px_1fr]">
            <div className="flex flex-col items-center justify-center gap-2 rounded-xl border border-slate-700/80 bg-[#091826]/95 p-4 text-center">
              <span className="rounded-full bg-sky-500/20 px-3 py-0.5 text-[10px] font-black tracking-wider text-sky-300 uppercase">
                Partida Carregada
              </span>
              {playUrl && <QrCodeSvg value={playUrl} />}
              <p className="text-xs text-slate-300">
                Celulares já conectados migram sozinhos; novos aparelhos podem escanear para reivindicar seu carro.
              </p>
              {playUrl && (
                <a
                  href={playUrl}
                  className="font-mono-tabular break-all rounded-md border border-sky-400/40 bg-slate-900 px-2 py-1 text-[11px] font-semibold text-sky-300"
                >
                  {playUrl}
                </a>
              )}
            </div>

            <div className="flex flex-col justify-between gap-4">
              <div>
                <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-700 pb-2.5">
                  <div>
                    <h1 className="text-xl font-black text-white">Retomada de Assentos</h1>
                    <p className="text-xs text-sky-200">
                      {room.trackName} · Volta {race.leaderLap}/{totalLaps} ·{' '}
                      {formatWeatherName(race.weather.currentWeather)} · Rodada {race.round}
                    </p>
                  </div>
                  <span className="font-mono-tabular rounded-full bg-sky-500/20 px-3 py-1 text-xs font-black text-sky-200">
                    {claimedActiveSeatCount}/{activeSeatCars.length} ativos prontos
                  </span>
                </div>

                {integrityWarning && isHost && (
                  <div
                    role="status"
                    className="mt-2.5 rounded-lg border border-amber-400/60 bg-amber-950/60 px-3 py-1.5 text-xs text-amber-100"
                  >
                    ⚠️ {integrityWarning}
                  </div>
                )}

                <ul className="mt-3 space-y-2">
                  {race.cars.map((car) => {
                    const pilot = room.pilots.find((p) => p.id === car.pilotId);
                    const spec = getCarColorSpec(car.color);
                    const isInactive = car.status === 'finished' || car.status === 'abandoned';
                    const claimed = pilot?.seatClaimed === true;
                    return (
                      <li
                        key={car.pilotId}
                        className={`flex flex-wrap items-center justify-between gap-2 rounded-xl border px-3 py-2 text-xs ${
                          isInactive
                            ? 'border-slate-700/60 bg-[#091826]/60 opacity-65'
                            : claimed
                              ? 'border-emerald-400/60 bg-emerald-950/35'
                              : 'border-amber-400/50 bg-[#13283a]'
                        }`}
                      >
                        <div className="flex items-center gap-2.5">
                          <span
                            className="h-3.5 w-3.5 rounded-full border border-white/80"
                            style={{ backgroundColor: spec.hex }}
                          />
                          <div>
                            <span className="font-bold text-white">{car.name}</span>{' '}
                            <span className="text-slate-300">({spec.name})</span>
                            <div className="font-mono-tabular text-[11px] text-sky-200">
                              P{car.position} · V{car.lap}/{totalLaps} · {formatGear(car.gear)} ·{' '}
                              {formatTireShort(car.tireType)}
                            </div>
                          </div>
                        </div>

                        <div className="flex flex-wrap items-center gap-1.5">
                          {isInactive ? (
                            <span className="rounded-full bg-slate-700 px-2.5 py-0.5 text-[11px] font-bold text-slate-300">
                              {car.status === 'abandoned'
                                ? 'Abandono (informativo)'
                                : 'Finalizou (informativo)'}
                            </span>
                          ) : claimed ? (
                            <span className="rounded-full bg-emerald-500/20 px-2.5 py-0.5 text-[11px] font-bold text-emerald-300">
                              Reivindicado
                            </span>
                          ) : (
                            <span className="rounded-full bg-amber-500/20 px-2.5 py-0.5 text-[11px] font-bold text-amber-200">
                              Aguardando reivindicação
                            </span>
                          )}

                          {isHost && !isInactive && claimed && (
                            <button
                              type="button"
                              disabled={hostBusy}
                              onClick={() =>
                                void runHostOp(async () => {
                                  await client.removeHostPilot(car.pilotId);
                                }, `Assento de ${car.name} desvinculado.`)
                              }
                              className="rounded border border-amber-400/60 bg-amber-950/60 px-2 py-0.5 text-[11px] font-bold text-amber-100 hover:bg-amber-900"
                            >
                              Desvincular
                            </button>
                          )}

                          {isHost && !isInactive && (
                            <button
                              type="button"
                              disabled={hostBusy}
                              onClick={() =>
                                void runHostOp(async () => {
                                  const res = await client.abandonHostPilot(car.pilotId);
                                  setRoom(res.room);
                                }, `Abandono manual declarado para ${car.name}.`)
                              }
                              className="rounded border border-red-500/50 bg-red-950/60 px-2 py-0.5 text-[11px] font-bold text-red-200 hover:bg-red-900/70"
                            >
                              Abandono
                            </button>
                          )}
                        </div>
                      </li>
                    );
                  })}
                </ul>
              </div>

              {isHost && (
                <div className="flex flex-wrap items-center justify-between gap-2 border-t border-slate-700 pt-3">
                  <button
                    type="button"
                    disabled={hostBusy}
                    onClick={() =>
                      void runHostOp(async () => {
                        const res = await client.cancelHostRace();
                        setRoom(res.room);
                      }, 'Retomada cancelada — retorno ao Lobby.')
                    }
                    className="rounded-lg border border-slate-600 bg-slate-800 px-3 py-2 text-xs font-bold text-slate-200 hover:bg-slate-700"
                  >
                    Cancelar para o Lobby
                  </button>
                  <button
                    type="button"
                    disabled={hostBusy || !allActiveSeatsClaimed}
                    onClick={() =>
                      void runHostOp(async () => {
                        const snap = await client.resumeHostRace();
                        setRoom(snap);
                      }, 'Corrida retomada com sucesso!')
                    }
                    className="rounded-lg bg-emerald-600 px-5 py-2 text-xs font-black text-white shadow-lg hover:bg-emerald-500 disabled:cursor-not-allowed disabled:opacity-45"
                  >
                    ▶ Retomar Corrida
                  </button>
                </div>
              )}
            </div>
          </div>
        )}

        {/* Cartão Central de Corrida Pausada */}
        {room && race && room.phase === 'paused' && (
          <div className="relative z-10 mx-4 w-full max-w-md rounded-2xl border-2 border-amber-400/80 bg-[#0d2233]/95 p-6 text-center shadow-2xl backdrop-blur-sm">
            <div className="text-4xl" aria-hidden="true">
              ⏸️
            </div>
            <h1 className="mt-2 text-2xl font-black text-amber-200">Corrida Pausada</h1>
            <p className="mt-2 text-sm text-slate-300">
              Os comandos nos Painéis de Controle estão temporariamente bloqueados. Aguarde o
              Anfitrião retomar a prova.
            </p>
            {isHost && (
              <div className="mt-4 flex justify-center">
                <button
                  type="button"
                  disabled={hostBusy}
                  onClick={() =>
                    void runHostOp(async () => {
                      const snap = await client.resumeHostRace();
                      setRoom(snap);
                    }, 'Corrida retomada.')
                  }
                  className="rounded-lg bg-emerald-600 px-5 py-2 text-xs font-black text-white shadow-lg hover:bg-emerald-500"
                >
                  ▶ Retomar Corrida
                </button>
              </div>
            )}
          </div>
        )}

        {/* Cartão Central de Pódio Final */}
        {room && race && room.phase === 'finished' && (
          <div className="relative z-10 mx-4 w-full max-w-2xl rounded-2xl border-2 border-amber-400/70 bg-[#0d2233]/95 p-6 shadow-2xl backdrop-blur-sm">
            <div className="text-center">
              <div className="text-3xl" aria-hidden="true">
                🏁
              </div>
              <span className="text-xs font-black tracking-widest text-amber-300 uppercase">
                Bandeirada Final
              </span>
              <h1 className="mt-1 text-2xl font-black text-white">Pódio Oficial</h1>
            </div>

            <ol className="mt-4 space-y-2">
              {race.standings.map((st) => {
                const spec = getCarColorSpec(st.color);
                const medal =
                  st.position === 1
                    ? '🥇'
                    : st.position === 2
                      ? '🥈'
                      : st.position === 3
                        ? '🥉'
                        : `P${st.position}`;
                return (
                  <li
                    key={st.pilotId}
                    className={`flex items-center justify-between rounded-xl border px-4 py-2.5 text-sm ${
                      st.position === 1
                        ? 'border-amber-400 bg-amber-950/40'
                        : 'border-slate-700 bg-[#13283a]'
                    }`}
                  >
                    <div className="flex items-center gap-3">
                      <span className="font-mono-tabular w-8 text-center font-black text-amber-300">
                        {medal}
                      </span>
                      <span
                        className="h-4 w-4 rounded-full border border-white/80"
                        style={{ backgroundColor: spec.hex }}
                      />
                      <span className="font-extrabold text-white">{st.name}</span>
                      <span className="text-xs text-slate-400">(Grid #{st.gridPosition})</span>
                    </div>
                    <span className="font-mono-tabular text-xs font-bold text-sky-200">
                      {st.status === 'abandoned'
                        ? 'Abandono'
                        : st.status === 'finished'
                          ? `${st.lap}/${totalLaps} voltas · Finalizou`
                          : `${st.lap}/${totalLaps} voltas`}
                    </span>
                  </li>
                );
              })}
            </ol>

            {isHost && (
              <div className="mt-5 flex flex-wrap items-center justify-center gap-3 border-t border-slate-700 pt-4">
                <button
                  type="button"
                  disabled={hostBusy}
                  onClick={() =>
                    void runHostOp(async () => {
                      const res = await client.newHostRaceSameGroup();
                      setRoom(res.room);
                      setHostExtras({ canUndo: false, undoDepth: 0 });
                    }, 'Nova Corrida (mesmo grupo) pronta no Lobby.')
                  }
                  className="rounded-lg bg-emerald-600 px-4 py-2 text-xs font-black text-white shadow-lg hover:bg-emerald-500"
                >
                  Nova Corrida (mesmo grupo)
                </button>
                <button
                  type="button"
                  disabled={hostBusy}
                  onClick={() => {
                    setHostOpen(true);
                    setRibbonConfirm({ kind: 'reset' });
                  }}
                  className="rounded-lg border border-red-500/60 bg-red-950/70 px-4 py-2 text-xs font-bold text-red-200 hover:bg-red-900/70"
                >
                  Resetar Sala
                </button>
              </div>
            )}
          </div>
        )}
      </main>

      {/* Dock Inferior Horizontal de 6 Cartões (Variante B) */}
      <footer className="grid shrink-0 grid-cols-2 gap-2 border-t border-[#1e425e] bg-[#0a1926] px-4 py-2 sm:grid-cols-3 lg:grid-cols-6">
        {Array.from({ length: 6 }, (_, idx) => {
          if (race) {
            const standing = race.standings[idx];
            const car = standing
              ? race.cars.find((c) => c.pilotId === standing.pilotId)
              : undefined;
            if (!car) {
              return (
                <div
                  key={`slot-${idx}`}
                  className="flex h-[74px] items-center justify-center rounded-lg border border-dashed border-slate-700/70 bg-[#0d1f2f]/60 text-xs text-slate-500"
                >
                  Vaga {idx + 1} livre
                </div>
              );
            }
            const pilotMeta = room?.pilots.find((p) => p.id === car.pilotId);
            const spec = getCarColorSpec(car.color);
            const isTurn = race.phase !== 'finished' && race.activePilotId === car.pilotId;
            const intentText =
              activeIntent && activeIntent.pilotId === car.pilotId
                ? summarizeIntentText(activeIntent)
                : null;
            const statusText =
              car.status === 'abandoned'
                ? 'ABAND.'
                : car.status === 'finished'
                  ? 'FINALIZOU'
                  : car.status === 'gravel'
                    ? 'BRITA'
                    : car.status === 'oil_spin'
                      ? 'DERRAP.'
                      : car.status === 'pit' || car.status === 'pit_stopped'
                        ? 'BOXES'
                        : null;

            return (
              <div
                key={car.pilotId}
                data-dock-card={car.pilotId}
                data-active-turn={isTurn ? 'true' : 'false'}
                className={`flex h-[74px] flex-col justify-between overflow-hidden rounded-lg border bg-[#13283a] transition ${
                  car.status === 'abandoned' ? 'opacity-45' : ''
                } ${
                  isTurn
                    ? '-translate-y-0.5 border-2 border-yellow-400 shadow-[0_0_16px_rgba(250,204,21,0.35)]'
                    : 'border-slate-700'
                }`}
              >
                <div className="h-1 w-full shrink-0" style={{ backgroundColor: spec.hex }} />
                <div className="flex flex-1 flex-col justify-between px-2 py-1">
                  <div className="flex items-center justify-between gap-1">
                    <div className="flex min-w-0 items-center gap-1.5">
                      <span className="font-mono-tabular text-xs font-black text-yellow-400">
                        P{car.position}
                      </span>
                      <span className="truncate text-xs font-bold text-white">{car.name}</span>
                    </div>
                    <span
                      className={`h-2 w-2 shrink-0 rounded-full ${
                        pilotMeta?.connected ? 'bg-emerald-400' : 'bg-amber-400'
                      }`}
                      title={pilotMeta?.connected ? 'Conectado' : 'Desconectado'}
                    />
                  </div>

                  <div className="font-mono-tabular flex items-center justify-between gap-1 text-[10px] font-bold text-slate-200">
                    <span>{formatGear(car.gear)}</span>
                    <span
                      className={`rounded px-1 text-[9px] font-black ${
                        car.tireType === 'rain'
                          ? 'bg-sky-600 text-white'
                          : 'bg-slate-200 text-slate-950'
                      } ${car.tireMismatch ? 'ring-2 ring-red-500' : ''}`}
                    >
                      {formatTireShort(car.tireType)}
                    </span>
                    <span className="text-sky-300">VL{car.vl}</span>
                    <span>
                      V{car.lap}/{totalLaps}
                    </span>
                  </div>

                  <div className="truncate text-[10px] font-bold">
                    {intentText ? (
                      <span className="text-emerald-300">{intentText}</span>
                    ) : statusText ? (
                      <span className="text-amber-300">{statusText}</span>
                    ) : isTurn ? (
                      <span className="text-yellow-300">● Em decisão…</span>
                    ) : (
                      <span className="text-slate-400">Aguardando turno</span>
                    )}
                  </div>
                </div>
              </div>
            );
          }

          const pilot = room?.pilots[idx];
          if (!pilot) {
            return (
              <div
                key={`slot-${idx}`}
                className="flex h-[74px] items-center justify-center rounded-lg border border-dashed border-slate-700/70 bg-[#0d1f2f]/60 text-xs text-slate-500"
              >
                Vaga {idx + 1} livre
              </div>
            );
          }
          const spec = getCarColorSpec(pilot.color);
          return (
            <div
              key={pilot.id}
              className="flex h-[74px] flex-col justify-between overflow-hidden rounded-lg border border-slate-700 bg-[#13283a]"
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

      {isHost && transferModal && (
        <TransferQrModal transfer={transferModal} onClose={() => setTransferModal(null)} />
      )}
    </div>
  );
}

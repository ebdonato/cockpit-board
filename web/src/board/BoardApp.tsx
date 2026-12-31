import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  ApiError,
  CockpitClient,
  CockpitSocket,
  applyPresenceUpdate,
  type ConnectionState,
} from '../shared/client';
import { getEquipe, pilotEquipeLabel } from '../shared/colors';
import type {
  AutosaveStatus,
  CarStatus,
  GameEvent,
  HostExtras,
  HostNetworkResponse,
  HostTracksResponse,
  HostTransferResponse,
  IntentFrame,
  RoomSettings,
  RoomSnapshot,
  ServerInfo,
  TrackDefinition,
  TrackValidationError,
  WsServerFrame,
} from '../shared/protocol';
import { triggerJsonDownload } from '../shared/download';
import {
  countActiveSeatClaims,
  extractValidationErrors,
  formatFinishRule,
  formatTurnOrder,
  mergeNetworkIntoServerInfo,
  type PendingHostConfirm,
} from '../shared/hostHelpers';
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
  createWebBoardAudio,
  type BoardAudio,
  type MusicMode,
} from './boardAudio';
import {
  createBoardChoreography,
  type BoardChoreography,
  type SlidingCarOverride,
} from './boardChoreography';
import { CockpitSignature } from './CockpitSignature';
import { HostRibbon } from './HostRibbon';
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
  audio?: BoardAudio;
}

function mapPhaseToMusicMode(phase: RoomSnapshot['phase'] | undefined): MusicMode {
  switch (phase) {
    case 'lobby':
    case 'seat_claim':
      return 'lobby';
    case 'starting':
    case 'racing':
      return 'race';
    case 'paused':
      return 'paused';
    case 'finished':
      return 'finished';
    default:
      return 'off';
  }
}

const MUSIC_ENABLED_STORAGE_KEY = 'cockpit.board.musicEnabled';
const SFX_ENABLED_STORAGE_KEY = 'cockpit.board.sfxEnabled';
const COLLISION_SHAKE_DURATION_MS = 380;
const NON_ACTIVATION_KEYS = new Set([
  'Shift',
  'Control',
  'Alt',
  'AltGraph',
  'Meta',
  'CapsLock',
  'NumLock',
  'ScrollLock',
  'Tab',
  'Escape',
  'F1',
  'F2',
  'F3',
  'F4',
  'F5',
  'F6',
  'F7',
  'F8',
  'F9',
  'F10',
  'F11',
  'F12',
]);

function readStoredAudioFlag(key: string, fallback: boolean): boolean {
  try {
    const raw = window.localStorage.getItem(key);
    if (raw === 'true') return true;
    if (raw === 'false') return false;
  } catch {
    // Ignore storage access errors.
  }
  return fallback;
}

function writeStoredAudioFlag(key: string, value: boolean): void {
  try {
    window.localStorage.setItem(key, String(value));
  } catch {
    // Ignore storage write errors.
  }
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
  audio: providedAudio,
}: BoardAppProps) {
  const client = useMemo(() => providedClient ?? new CockpitClient(), [providedClient]);
  const ownedAudioRef = useRef<BoardAudio | null>(null);
  const getAudio = useCallback((): BoardAudio => {
    if (providedAudio) return providedAudio;
    if (!ownedAudioRef.current) {
      ownedAudioRef.current = createWebBoardAudio();
    }
    return ownedAudioRef.current;
  }, [providedAudio]);

  useEffect(() => {
    const audio = getAudio();
    return () => {
      audio.dispose?.();
      if (!providedAudio) {
        ownedAudioRef.current = null;
      }
    };
  }, [getAudio, providedAudio]);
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
  const roomRef = useRef<RoomSnapshot | null>(null);
  const trackRef = useRef<TrackDefinition | null>(null);
  roomRef.current = room;
  trackRef.current = track;
  const commitRoom = useCallback((nextRoom: RoomSnapshot) => {
    roomRef.current = nextRoom;
    setRoom(nextRoom);
  }, []);
  const [slidingCar, setSlidingCar] = useState<SlidingCarOverride | null>(null);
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
  const [ribbonConfirm, setRibbonConfirm] = useState<PendingHostConfirm>(null);
  const [shutdownMsg, setShutdownMsg] = useState<string | null>(null);
  const [activeIntent, setActiveIntent] = useState<IntentFrame | null>(null);
  const [eventBanner, setEventBanner] = useState<BannerState | null>(null);
  const [boardShake, setBoardShake] = useState(false);
  const shakeTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const clearCollisionShake = useCallback(() => {
    if (shakeTimerRef.current !== null) {
      clearTimeout(shakeTimerRef.current);
      shakeTimerRef.current = null;
    }
    setBoardShake(false);
  }, []);
  const triggerCollisionShake = useCallback(() => {
    if (shakeTimerRef.current !== null) {
      clearTimeout(shakeTimerRef.current);
    }
    setBoardShake(true);
    shakeTimerRef.current = setTimeout(() => {
      shakeTimerRef.current = null;
      setBoardShake(false);
    }, COLLISION_SHAKE_DURATION_MS);
  }, []);
  const clearCollisionShakeRef = useRef(clearCollisionShake);
  clearCollisionShakeRef.current = clearCollisionShake;
  const triggerCollisionShakeRef = useRef(triggerCollisionShake);
  triggerCollisionShakeRef.current = triggerCollisionShake;
  const [musicEnabled, setMusicEnabled] = useState<boolean>(() =>
    readStoredAudioFlag(MUSIC_ENABLED_STORAGE_KEY, true),
  );
  const [sfxEnabled, setSfxEnabled] = useState<boolean>(() =>
    readStoredAudioFlag(SFX_ENABLED_STORAGE_KEY, true),
  );
  const sfxEnabledRef = useRef(sfxEnabled);
  sfxEnabledRef.current = sfxEnabled;
  const getAudioRef = useRef(getAudio);
  getAudioRef.current = getAudio;
  const choreographyRef = useRef<BoardChoreography | null>(null);
  if (!choreographyRef.current) {
    choreographyRef.current = createBoardChoreography({
      getAudio: () => getAudioRef.current(),
      isSfxEnabled: () => sfxEnabledRef.current,
      getRoom: () => roomRef.current,
      getTrack: () => trackRef.current,
      onSlideFrame: setSlidingCar,
      onClearIntent: () => setActiveIntent(null),
      onCollisionImpact: () => triggerCollisionShakeRef.current(),
      onClearShake: () => clearCollisionShakeRef.current(),
    });
  }
  const resetBoardToRoom = useCallback(
    (
      nextRoom: RoomSnapshot | undefined,
      options: { resetDraftFromPrev?: boolean; clearIntent?: boolean } = {},
    ) => {
      choreographyRef.current?.cancelAndCommitPending();
      clearCollisionShake();
      if (!nextRoom) return;
      commitRoom(nextRoom);
      if (options.resetDraftFromPrev) {
        setDraftSettings((prev) => prev ?? nextRoom.settings);
      }
      if (options.clearIntent) {
        setActiveIntent(null);
      }
    },
    [clearCollisionShake, commitRoom],
  );
  const applyHostRoom = useCallback(
    (nextRoom: RoomSnapshot) => {
      resetBoardToRoom(nextRoom);
    },
    [resetBoardToRoom],
  );
  useEffect(() => {
    return () => {
      choreographyRef.current?.dispose();
      choreographyRef.current = null;
      if (shakeTimerRef.current !== null) {
        clearTimeout(shakeTimerRef.current);
        shakeTimerRef.current = null;
      }
    };
  }, []);

  const fileInputRef = useRef<HTMLInputElement | null>(null);
  const saveFileInputRef = useRef<HTMLInputElement | null>(null);

  const loadActiveTrack = useCallback(async () => {
    try {
      const resp = await client.fetchTrack();
      trackRef.current = resp.track;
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
        if (!roomRef.current || snap.seq > roomRef.current.seq) {
          commitRoom(snap);
          setDraftSettings(snap.settings);
        }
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
        const choreography = choreographyRef.current;
        if (frame.type === 'snapshot') {
          resetBoardToRoom(frame.room, { resetDraftFromPrev: true, clearIntent: true });
          if (frame.host) {
            setHostExtras(frame.host);
            if (frame.host.autosave) setAutosaveStatus(frame.host.autosave);
          }
        } else if (frame.type === 'state_update') {
          const nextBanner = buildEventBanner(frame.events, frame.room);
          const commitFinal = () => {
            commitRoom(frame.room);
            setDraftSettings((prev) => prev ?? frame.room.settings);
            if (frame.host) {
              setHostExtras(frame.host);
              if (frame.host.autosave) setAutosaveStatus(frame.host.autosave);
            }
            if (nextBanner) {
              setEventBanner(nextBanner);
            }
          };
          if (choreography) {
            choreography.handleStateUpdate(frame, commitFinal);
          } else {
            commitFinal();
          }
        } else if (frame.type === 'intent') {
          setActiveIntent(frame.actionId ? frame : null);
        } else if (frame.type === 'presence') {
          setRoom((curr) => {
            const next = curr ? applyPresenceUpdate(curr, frame.pilotId, frame.connected) : curr;
            roomRef.current = next;
            return next;
          });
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
        } else if (frame.type === 'resync') {
          resetBoardToRoom(frame.room, { resetDraftFromPrev: true, clearIntent: true });
        } else if (frame.type === 'shutdown') {
          setShutdownMsg(frame.message);
        }
      },
    });
    socket.connect();
    return () => socket.disconnect();
  }, [commitRoom, isHost, resetBoardToRoom, triggerUiReload, webSocketFactory, wsUrl]);

  useEffect(() => {
    if (room) {
      setDraftSettings(room.settings);
    }
  }, [room?.seq]);

  const musicMode = mapPhaseToMusicMode(room?.phase);
  useEffect(() => {
    getAudio().setMusicMode(musicMode);
  }, [getAudio, musicMode]);

  useEffect(() => {
    writeStoredAudioFlag(MUSIC_ENABLED_STORAGE_KEY, musicEnabled);
    getAudio().setMusicEnabled(musicEnabled);
  }, [getAudio, musicEnabled]);

  useEffect(() => {
    writeStoredAudioFlag(SFX_ENABLED_STORAGE_KEY, sfxEnabled);
    getAudio().setSfxEnabled(sfxEnabled);
  }, [getAudio, sfxEnabled]);

  useEffect(() => {
    if (musicMode !== 'off' && (musicEnabled || sfxEnabled)) {
      getAudio().tryAutoUnlock?.();
    }
  }, [getAudio, musicEnabled, musicMode, sfxEnabled]);

  const [audioNeedsGesture, setAudioNeedsGesture] = useState<boolean>(false);
  useEffect(() => {
    const audio = getAudio();
    const syncNeedsGesture = () => {
      setAudioNeedsGesture(audio.needsUserGesture?.() === true);
    };
    syncNeedsGesture();
    return audio.subscribe?.(syncNeedsGesture);
  }, [getAudio]);

  const showAudioUnlockHint =
    audioNeedsGesture && musicMode !== 'off' && (musicEnabled || sfxEnabled);

  useEffect(() => {
    let unlockedOnce = false;
    const attemptUnlock = () => {
      const audio = getAudio();
      if (typeof audio.isRunning === 'function') {
        if (!audio.isRunning()) {
          audio.unlock();
        }
        return;
      }
      if (!unlockedOnce) {
        unlockedOnce = true;
        audio.unlock();
      }
    };
    const handlePointerDown = () => {
      attemptUnlock();
    };
    const handleKeyDown = (e: KeyboardEvent) => {
      if (NON_ACTIVATION_KEYS.has(e.key)) return;
      attemptUnlock();
    };
    window.addEventListener('pointerdown', handlePointerDown, { capture: true });
    window.addEventListener('keydown', handleKeyDown, { capture: true });
    return () => {
      window.removeEventListener('pointerdown', handlePointerDown, true);
      window.removeEventListener('keydown', handleKeyDown, true);
    };
  }, [getAudio]);

  const playUrl = info?.playUrl ?? '';
  const totalLaps = room?.settings.totalLaps ?? 7;
  const race = room?.race ?? null;
  const leaderLap = race?.leaderLap ?? 0;

  // Render live race cars when race is active, or Lobby pilots parked on starting grid slots 1..N.
  const boardCars = useMemo<BoardCarRender[]>(() => {
    if (!track || !room) return [];
    if (race) {
      return race.cars.map((car) => {
        const override = slidingCar && slidingCar.pilotId === car.pilotId ? slidingCar : null;
        return {
          id: car.pilotId,
          name: car.name,
          color: car.color,
          position: car.position,
          q: override ? override.q : car.q,
          r: override ? override.r : car.r,
          direction: override ? override.direction : car.direction,
          gear: override ? override.gear : car.gear,
          status: mapBoardCarStatus(override ? override.status : car.status),
          gravelHex: override ? undefined : car.gravelHex,
          gravelDir: override ? undefined : car.gravelDir,
          isActiveTurn: race.phase === 'racing' && race.activePilotId === car.pilotId,
        };
      });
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
  }, [race, room, slidingCar, track]);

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
    const base = {
      carId: car.pilotId,
      carColor: car.color,
      from: p.from,
      path,
      direction: p.direction,
    };
    if (p.type === 'move' && p.gear !== undefined) {
      const om = getOutcomeMeta(p.outcome, p.causesAbandonment);
      const labelOutcome = p.triggersRestart && !p.causesAbandonment ? 'Nova Larg.' : om.short;
      return {
        ...base,
        label: `${formatGear(p.gear)}${p.useBrake ? '+F' : ''} · ${labelOutcome}`,
        tone: p.triggersRestart ? 'danger' : om.tone,
        gravelExitTo: p.gravelExitTo,
      };
    }
    if (p.type === 'gravel_return') {
      const om = getOutcomeMeta(p.outcome, p.causesAbandonment);
      return {
        ...base,
        label: `1ª · ${om.short}`,
        tone: om.tone,
      };
    }
    if (p.type === 'pit_request_release') {
      const om = getOutcomeMeta(p.outcome, p.causesAbandonment);
      return {
        ...base,
        label: `1ª · ${om.short}`,
        tone: 'pit',
      };
    }
    if (p.type === 'oil_straighten') {
      return {
        ...base,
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
      applyHostRoom(snap);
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
      applyHostRoom(snap);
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
      applyHostRoom(resp.room);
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
      applyHostRoom(res.room);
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
      applyHostRoom(res.room);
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
  const { activeSeatCars, claimedActiveSeatCount, allActiveSeatsClaimed } = useMemo(
    () => countActiveSeatClaims(room),
    [room],
  );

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

          {showAudioUnlockHint && (
            <button
              type="button"
              onClick={() => getAudio().unlock()}
              aria-label="Ativar áudio"
              title="O navegador bloqueou o som automático. Clique para ativar o áudio."
              className="rounded-md border border-amber-400/80 bg-amber-950/80 px-2.5 py-1.5 text-xs font-bold text-amber-100 transition hover:bg-amber-900"
            >
              🔇 Ativar áudio
            </button>
          )}

          <button
            type="button"
            onClick={() => setMusicEnabled((v) => !v)}
            aria-label="Música de fundo"
            aria-pressed={musicEnabled}
            title={musicEnabled ? 'Música de fundo: ligada' : 'Música de fundo: desligada'}
            className={`rounded-md border px-2.5 py-1.5 text-xs font-bold transition ${
              musicEnabled
                ? 'border-sky-400/70 bg-[#0f2940] text-sky-100 hover:bg-sky-900'
                : 'border-slate-600 bg-slate-900/80 text-slate-400 opacity-60 hover:bg-slate-800'
            }`}
          >
            🎵
          </button>

          <button
            type="button"
            onClick={() => setSfxEnabled((v) => !v)}
            aria-label="Efeitos sonoros"
            aria-pressed={sfxEnabled}
            title={sfxEnabled ? 'Efeitos sonoros: ligados' : 'Efeitos sonoros: desligados'}
            className={`rounded-md border px-2.5 py-1.5 text-xs font-bold transition ${
              sfxEnabled
                ? 'border-sky-400/70 bg-[#0f2940] text-sky-100 hover:bg-sky-900'
                : 'border-slate-600 bg-slate-900/80 text-slate-400 opacity-60 hover:bg-slate-800'
            }`}
          >
            🔊
          </button>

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
        <HostRibbon
          room={room}
          draftSettings={draftSettings}
          hostTracks={hostTracks}
          hostExtras={hostExtras}
          autosaveStatus={autosaveStatus}
          networkInfo={networkInfo}
          integrityWarning={integrityWarning}
          hostBusy={hostBusy}
          hostFeedback={hostFeedback}
          hostError={hostError}
          uploadErrors={uploadErrors}
          ribbonConfirm={ribbonConfirm}
          shutdownMsg={shutdownMsg}
          isRaceActive={isRaceActive}
          fileInputRef={fileInputRef}
          saveFileInputRef={saveFileInputRef}
          onDraftSettingsChange={setDraftSettings}
          onApplySettings={(e) => void handleApplySettings(e)}
          onSelectTrack={(id) => void handleSelectTrack(id)}
          onUploadTrackFile={(e) => void handleUploadTrackFile(e)}
          onRefreshTracks={() => void loadHostTracks()}
          onPauseRace={() =>
            void runHostOp(async () => {
              const snap = await client.pauseHostRace();
              applyHostRoom(snap);
            }, 'Corrida Pausada.')
          }
          onResumeRace={() =>
            void runHostOp(async () => {
              const snap = await client.resumeHostRace();
              applyHostRoom(snap);
            }, 'Corrida retomada.')
          }
          onUndo={() =>
            void runHostOp(async () => {
              const res = await client.undoHostAction();
              applyHostRoom(res.room);
              const nextBanner = buildEventBanner(res.events, res.room);
              if (nextBanner) setEventBanner(nextBanner);
              const st = await client.fetchHostStatus().catch(() => null);
              if (st) setHostExtras(st);
            }, 'Desfazer aplicado.')
          }
          onNewRaceSameGroup={() =>
            void runHostOp(async () => {
              const res = await client.newHostRaceSameGroup();
              applyHostRoom(res.room);
              setHostExtras({ canUndo: false, undoDepth: 0 });
            }, 'Nova Corrida (mesmo grupo) pronta no Lobby.')
          }
          onExportSave={() => void handleExportSave()}
          onSelectSaveFile={(e) => void handleSelectSaveFile(e)}
          onCreatePilotTransfer={(pilotId) =>
            void runHostOp(async () => {
              const tr = await client.createHostPilotTransfer(pilotId);
              setTransferModal(tr);
            })
          }
          onSetRibbonConfirm={setRibbonConfirm}
          onConfirmRibbonAction={(c) => {
            setRibbonConfirm(null);
            if (c.kind === 'finish_early') {
              void runHostOp(async () => {
                const res = await client.finishHostRaceEarly();
                applyHostRoom(res.room);
              }, 'Corrida encerrada antecipadamente.');
            } else if (c.kind === 'cancel') {
              void runHostOp(async () => {
                const res = await client.cancelHostRace();
                applyHostRoom(res.room);
                setHostExtras({ canUndo: false, undoDepth: 0 });
              }, 'Corrida cancelada.');
            } else if (c.kind === 'reset') {
              void runHostOp(async () => {
                const res = await client.resetHostRoom();
                applyHostRoom(res.room);
                setHostExtras({ canUndo: false, undoDepth: 0 });
              }, 'Sala resetada.');
            } else if (c.kind === 'abandon') {
              void runHostOp(async () => {
                const res = await client.abandonHostPilot(c.pilotId);
                applyHostRoom(res.room);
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
          onSelectNetwork={(val) =>
            void runHostOp(async () => {
              const updated = await client.selectHostNetwork(
                val === 'auto' ? { auto: true } : { ip: val },
              );
              setNetworkInfo(updated);
              setInfo((curr) => mergeNetworkIntoServerInfo(curr, updated));
            }, 'IP do QR code atualizado.')
          }
          onRefreshNetwork={() =>
            void runHostOp(async () => {
              const updated = await client.refreshHostNetwork();
              setNetworkInfo(updated);
              setInfo((curr) => mergeNetworkIntoServerInfo(curr, updated));
            }, 'IPs atualizados.')
          }
          onDirectShutdown={() =>
            void runHostOp(async () => {
              const res = await client.shutdownHostApp();
              setShutdownMsg(res.message);
            })
          }
          onDismissIntegrityWarning={() => setIntegrityWarning(null)}
        />
      )}

      {/* Palco Principal 16:9 — Tabuleiro SVG Procedural + Overlays de Fase */}
      <main
        data-board-shake={boardShake ? 'true' : undefined}
        className={`relative flex min-h-0 flex-1 items-center justify-center overflow-hidden${boardShake ? ' board-shake' : ''}`}
      >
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

                <CockpitSignature />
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
                    Equipe.
                  </div>
                ) : (
                  <ul className="space-y-1.5">
                    {room.pilots.map((pilot) => {
                      const colorSpec = getEquipe(pilot.color);
                      return (
                        <li
                          key={pilot.id}
                          className="flex items-center justify-between gap-3 rounded-lg border border-slate-700 bg-[#13283a] px-3 py-1.5"
                        >
                          <div className="flex items-center gap-2.5">
                            <span
                              className="inline-block h-3.5 w-3.5 rounded-full border border-white/80"
                              style={{ backgroundColor: colorSpec.hex }}
                              title={`${colorSpec.equipeName} (${colorSpec.colorName})`}
                            />
                            <span className="text-sm font-bold text-white">
                              {pilotEquipeLabel(pilot.name, pilot.color)}
                            </span>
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
                const spec = getEquipe(car.color);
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
                      <span className="font-bold text-white">{pilotEquipeLabel(car.name, car.color)}</span>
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
                    const spec = getEquipe(car.color);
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
                            <span className="font-bold text-white">
                              {pilotEquipeLabel(car.name, car.color)}
                            </span>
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
                                  applyHostRoom(res.room);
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
                        applyHostRoom(res.room);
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
                        applyHostRoom(snap);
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
                      applyHostRoom(snap);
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
                const spec = getEquipe(st.color);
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
                      <span className="font-extrabold text-white">{pilotEquipeLabel(st.name, st.color)}</span>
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
                      applyHostRoom(res.room);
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
            const spec = getEquipe(car.color);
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
                      <span className="truncate text-xs font-bold text-white">
                        {pilotEquipeLabel(car.name, car.color)}
                      </span>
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
          const spec = getEquipe(pilot.color);
          return (
            <div
              key={pilot.id}
              className="flex h-[74px] flex-col justify-between overflow-hidden rounded-lg border border-slate-700 bg-[#13283a]"
            >
              <div className="h-1 w-full" style={{ backgroundColor: spec.hex }} />
              <div className="flex flex-1 items-center justify-between px-2.5">
                <span className="truncate text-sm font-bold text-white">
                  {pilotEquipeLabel(pilot.name, pilot.color)}
                </span>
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

import { useEffect, useMemo, useRef, useState } from 'react';
import {
  ApiError,
  CockpitClient,
  CockpitSocket,
  SESSION_STORAGE_KEY,
  applyPresenceUpdate,
  clearSavedSession,
  loadSavedSession,
  parseSavedSession,
  saveSession,
  type ConnectionState,
  type SavedPilotSession,
} from '../shared/client';
import { EQUIPES, getEquipe, pilotEquipeLabel } from '../shared/colors';
import type {
  AvailableAction,
  CarColor,
  PilotActionPayload,
  PilotView,
  RoomSnapshot,
  WsServerFrame,
} from '../shared/protocol';
import { formatGear, formatWeatherName } from '../shared/raceMeta';
import { DirectionFan } from './DirectionFan';
import { GearArcSvg } from './GearArcSvg';
import { LaunchScreens } from './LaunchScreens';
import { PitStopControls } from './PitStopControls';
import { RecoveryControls } from './RecoveryControls';
import { SlideToConfirm } from './SlideToConfirm';
import { WearTracksBar } from './WearTracksBar';

export interface ControllerAppProps {
  client?: CockpitClient;
  wsUrl?: string;
  webSocketFactory?: (url: string) => WebSocket;
  initialTransferToken?: string | null;
  onUiReload?: () => void;
}

function readTransferTokenFromLocation(): string | null {
  try {
    const params = new URLSearchParams(window.location.search);
    const tok = params.get('transfer');
    return tok && tok.trim().length > 0 ? tok.trim() : null;
  } catch {
    return null;
  }
}

export function ControllerApp({
  client: providedClient,
  wsUrl,
  webSocketFactory,
  initialTransferToken,
  onUiReload,
}: ControllerAppProps) {
  const client = useMemo(() => providedClient ?? new CockpitClient(), [providedClient]);
  const triggerUiReload = useMemo(
    () => () => {
      if (onUiReload) {
        onUiReload();
      } else {
        window.location.reload();
      }
    },
    [onUiReload],
  );
  const transferTokenRef = useRef<string | null>(
    initialTransferToken !== undefined ? initialTransferToken : readTransferTokenFromLocation(),
  );

  const [helpOpen, setHelpOpen] = useState(false);

  const [session, setSession] = useState<SavedPilotSession | null>(() => loadSavedSession());
  const [claimingTransfer, setClaimingTransfer] = useState<boolean>(
    () => Boolean(transferTokenRef.current),
  );
  const [room, setRoom] = useState<RoomSnapshot | null>(null);
  const [self, setSelf] = useState<PilotView | null>(null);
  const [availableActions, setAvailableActions] = useState<AvailableAction[]>([]);
  const [connState, setConnState] = useState<ConnectionState>('connecting');
  const [nameInput, setNameInput] = useState('');
  const [selectedColor, setSelectedColor] = useState<CarColor | null>(null);
  const [selectedGear, setSelectedGear] = useState<number | null>(null);
  const [useBrake, setUseBrake] = useState(false);
  const [selectedActionId, setSelectedActionId] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const [statusMsg, setStatusMsg] = useState<string | null>(null);
  const [undoBanner, setUndoBanner] = useState<string | null>(null);
  const [pitFeedback, setPitFeedback] = useState<string | null>(null);
  const [shutdownMsg, setShutdownMsg] = useState<string | null>(null);

  const socketRef = useRef<CockpitSocket | null>(null);
  const initializedFormRef = useRef(false);

  // Live cross-tab session sync (Spec US #18): keep open tabs in the same browser synchronized
  // whenever another tab joins, claims a seat, completes a transfer, or leaves/unlinks.
  useEffect(() => {
    const handleStorage = (event: StorageEvent) => {
      if (event.key !== null && event.key !== SESSION_STORAGE_KEY) return;
      const next = event.key === null ? null : parseSavedSession(event.newValue);
      if (!next) {
        setSession(null);
        setSelf(null);
        setAvailableActions([]);
        setSelectedGear(null);
        setUseBrake(false);
        setSelectedActionId(null);
        initializedFormRef.current = false;
        return;
      }
      setSession((prev) => {
        if (prev && prev.pilotId === next.pilotId && prev.token === next.token) {
          return prev;
        }
        initializedFormRef.current = false;
        return next;
      });
      setSelectedGear(null);
      setUseBrake(false);
      setSelectedActionId(null);
    };
    window.addEventListener('storage', handleStorage);
    return () => {
      window.removeEventListener('storage', handleStorage);
    };
  }, []);

  // One-time device transfer takeover (/play?transfer=<token>)
  useEffect(() => {
    const token = transferTokenRef.current;
    if (!token) return;
    transferTokenRef.current = null;

    let active = true;
    setClaimingTransfer(true);
    setErrorMsg(null);
    client
      .claimTransfer(token)
      .then((res) => {
        if (!active) return;
        const nextSession: SavedPilotSession = { pilotId: res.pilotId, token: res.token };
        saveSession(nextSession);
        setSession(nextSession);
        setSelf({
          pilotId: res.pilot.id,
          name: res.pilot.name,
          color: res.pilot.color,
          connected: res.pilot.connected,
        });
        setNameInput(res.pilot.name);
        setSelectedColor(res.pilot.color);
        initializedFormRef.current = true;
        setStatusMsg('Carro assumido com sucesso neste aparelho!');
        try {
          const url = new URL(window.location.href);
          if (url.searchParams.has('transfer')) {
            url.searchParams.delete('transfer');
            window.history.replaceState({}, '', url.pathname + url.search + url.hash);
          }
        } catch {
          // Ignore non-browser / restricted history environments.
        }
      })
      .catch((err) => {
        if (!active) return;
        setErrorMsg(
          err instanceof ApiError
            ? err.message
            : 'Não foi possível concluir a transferência de aparelho.',
        );
      })
      .finally(() => {
        if (active) setClaimingTransfer(false);
      });

    return () => {
      active = false;
    };
  }, [client]);

  // Initial room fetch
  useEffect(() => {
    let active = true;
    client
      .fetchRoom()
      .then((snap) => {
        if (!active) return;
        setRoom(snap);
        if (session) {
          const existing = snap.pilots.find((p) => p.id === session.pilotId);
          if (existing) {
            setSelf({
              pilotId: existing.id,
              name: existing.name,
              color: existing.color,
              connected: existing.connected,
            });
            if (!initializedFormRef.current) {
              setNameInput(existing.name);
              setSelectedColor(existing.color);
              initializedFormRef.current = true;
            }
          }
        }
      })
      .catch(() => {
        // WS will populate snapshot on connect.
      });
    return () => {
      active = false;
    };
  }, [client]);

  // Persistent WebSocket with automatic reconnect & post-connect auth
  useEffect(() => {
    const sock = new CockpitSocket({
      url: wsUrl,
      auth: session ? { type: 'pilot', token: session.token } : { type: 'anonymous' },
      webSocketFactory,
      onConnectionChange: setConnState,
      onFrame: (frame: WsServerFrame) => {
        if (frame.type === 'snapshot' || frame.type === 'state_update') {
          setRoom(frame.room);
          if (frame.availableActions !== undefined) {
            setAvailableActions(frame.availableActions);
          }
          if (frame.type === 'state_update') {
            const undoEv = frame.events.find((e) => e.type === 'undo_applied');
            if (undoEv && undoEv.type === 'undo_applied') {
              setUndoBanner(
                undoEv.reason
                  ? `↩️ Anfitrião acionou Desfazer: ${undoEv.reason}`
                  : '↩️ Anfitrião acionou Desfazer — última jogada revertida.',
              );
            } else if (
              frame.events.some(
                (e) =>
                  e.type === 'car_moved' ||
                  e.type === 'tire_chosen' ||
                  e.type === 'launch_rolled' ||
                  e.type === 'oil_straightened' ||
                  e.type === 'gravel_returned' ||
                  e.type === 'pit_action' ||
                  e.type === 'stayed_stopped' ||
                  e.type === 'new_race_ready' ||
                  e.type === 'race_canceled' ||
                  e.type === 'room_reset',
              )
            ) {
              setUndoBanner(null);
            }
            const myId = frame.self?.pilotId ?? session?.pilotId;
            if (myId) {
              const pitEv = [...frame.events]
                .reverse()
                .find((e) => e.type === 'pit_action' && e.pilotId === myId);
              if (pitEv && pitEv.type === 'pit_action') {
                if (pitEv.pitAction === 'pit_request_release' && pitEv.released === false) {
                  const diceStr =
                    pitEv.dice && pitEv.dice.length === 2
                      ? `${pitEv.dice[0]}+${pitEv.dice[1]}`
                      : '2d6';
                  if (pitEv.reason === 'pit_blocked') {
                    setPitFeedback(
                      `🎲 ${diceStr} — Sinal OK, mas saídas bloqueadas (A-16). Permanece em PM.`,
                    );
                  } else {
                    setPitFeedback(
                      `🎲 ${diceStr} — Dobradinha! Permanece em PM nos Boxes.`,
                    );
                  }
                } else if (pitEv.pitAction === 'pit_request_release' && pitEv.released) {
                  setPitFeedback(null);
                } else if (pitEv.pitAction === 'entered_pit_stop') {
                  setPitFeedback(null);
                }
              }
            }
          }
          if (frame.self) {
            setSelf(frame.self);
            if (!initializedFormRef.current) {
              setNameInput(frame.self.name);
              setSelectedColor(frame.self.color);
              initializedFormRef.current = true;
            }
          } else if (session) {
            const stillExists = frame.room.pilots.some((p) => p.id === session.pilotId);
            if (!stillExists) {
              clearSavedSession();
              setSession(null);
              setSelf(null);
              setAvailableActions([]);
              initializedFormRef.current = false;
            }
          }
        } else if (frame.type === 'presence') {
          setRoom((curr) =>
            curr ? applyPresenceUpdate(curr, frame.pilotId, frame.connected) : curr,
          );
          setSelf((curr) =>
            curr && curr.pilotId === frame.pilotId
              ? { ...curr, connected: frame.connected }
              : curr,
          );
        } else if (
          frame.type === 'error' &&
          (frame.error.code === 'UNAUTHORIZED' ||
            frame.error.code === 'SESSION_TRANSFERRED' ||
            frame.error.code === 'ROOM_RESET' ||
            frame.error.code === 'PILOT_REMOVED' ||
            frame.error.code === 'PILOT_LEFT' ||
            frame.error.code === 'SAVE_LOADED' ||
            frame.error.code === 'SEAT_RELEASED' ||
            frame.error.code === 'PILOT_ABANDONED')
        ) {
          clearSavedSession();
          setSession(null);
          setSelf(null);
          setAvailableActions([]);
          initializedFormRef.current = false;
          if (frame.error.code === 'SAVE_LOADED' || frame.error.code === 'SEAT_RELEASED') {
            setStatusMsg(frame.error.message);
            setErrorMsg(null);
          } else {
            setErrorMsg(frame.error.message);
          }
        } else if (frame.type === 'ui_changed') {
          if (frame.slots.controller !== 'official') {
            triggerUiReload();
          }
        } else if (frame.type === 'shutdown') {
          setShutdownMsg(frame.message);
        }
      },
    });
    socketRef.current = sock;
    sock.connect();
    return () => {
      sock.disconnect();
      socketRef.current = null;
    };
  }, [session?.token, triggerUiReload, webSocketFactory, wsUrl]);

  // Auto-select first free color when not yet joined
  const takenColors = useMemo(() => {
    const set = new Set<CarColor>();
    for (const p of room?.pilots ?? []) {
      if (!self || p.id !== self.pilotId) {
        set.add(p.color);
      }
    }
    return set;
  }, [room?.pilots, self]);

  useEffect(() => {
    if (!self && (!selectedColor || takenColors.has(selectedColor))) {
      const firstFree = EQUIPES.find((c) => !takenColors.has(c.id));
      setSelectedColor(firstFree ? firstFree.id : null);
    }
  }, [self, selectedColor, takenColors]);

  const race = room?.race ?? null;
  const myCar = useMemo(() => {
    if (!race || !self) return null;
    return race.cars.find((c) => c.pilotId === self.pilotId) ?? null;
  }, [race, self]);

  const isMyTurn = Boolean(race && self && race.activePilotId === self.pilotId);

  const moveActions = useMemo(
    () => availableActions.filter((a) => a.type === 'move'),
    [availableActions],
  );

  const recoveryMode = useMemo<'oil_straighten' | 'gravel_return' | 'stay_stopped' | null>(() => {
    if (!isMyTurn || availableActions.length === 0) return null;
    if (availableActions.some((a) => a.type === 'oil_straighten')) return 'oil_straighten';
    if (availableActions.some((a) => a.type === 'gravel_return')) return 'gravel_return';
    if (availableActions.length === 1 && availableActions[0].type === 'stay_stopped') {
      return 'stay_stopped';
    }
    return null;
  }, [availableActions, isMyTurn]);

  const recoveryActions = useMemo(() => {
    if (!recoveryMode) return [];
    return availableActions.filter((a) => a.type === recoveryMode);
  }, [availableActions, recoveryMode]);

  const isPitStopMode = useMemo(() => {
    if (!isMyTurn || !myCar || myCar.status !== 'pit_stopped') return false;
    return availableActions.some(
      (a) =>
        a.type === 'pit_repair' ||
        a.type === 'pit_change_tire' ||
        a.type === 'pit_request_release',
    );
  }, [availableActions, isMyTurn, myCar]);

  const legalGears = useMemo(() => {
    const set = new Set<number>();
    for (const a of moveActions) {
      if (a.gear !== undefined) set.add(a.gear);
    }
    return Array.from(set).sort((a, b) => a - b);
  }, [moveActions]);

  // Reset turn selection whenever seq changes or turn leaves us.
  useEffect(() => {
    if (!isMyTurn || (moveActions.length === 0 && !recoveryMode && !isPitStopMode)) {
      setSelectedGear(null);
      setSelectedActionId(null);
      setUseBrake(false);
      return;
    }
    setSelectedActionId(null);
    setUseBrake(false);
    if (moveActions.length === 0) {
      setSelectedGear(null);
      return;
    }
    setSelectedGear((prev) => {
      if (prev !== null && legalGears.includes(prev)) return prev;
      if (myCar && legalGears.includes(myCar.gear)) return myCar.gear;
      return legalGears[0] ?? null;
    });
  }, [room?.seq, isMyTurn, legalGears.join(','), myCar?.gear, recoveryMode, isPitStopMode, moveActions.length]);

  const actionsForSelectedGear = useMemo(() => {
    if (selectedGear === null) return [];
    return moveActions.filter(
      (a) => a.gear === selectedGear && Boolean(a.useBrake) === useBrake,
    );
  }, [moveActions, selectedGear, useBrake]);

  const canBrakeForSelectedGear = useMemo(() => {
    if (selectedGear === null) return false;
    return moveActions.some((a) => a.gear === selectedGear && a.useBrake === true);
  }, [moveActions, selectedGear]);

  const selectedAction = useMemo(
    () => availableActions.find((a) => a.actionId === selectedActionId) ?? null,
    [availableActions, selectedActionId],
  );

  function publishIntent(actionId: string | null) {
    if (!session) return;
    void client.setPilotIntent(session.token, actionId).catch(() => {
      // Ephemeral preview errors are non-blocking.
    });
  }

  function findMatchingMoveAction(
    nextGear: number,
    nextUseBrake: boolean,
  ): AvailableAction | null {
    if (!selectedAction || selectedAction.type !== 'move') return null;
    const candidates = moveActions.filter(
      (a) => a.gear === nextGear && Boolean(a.useBrake) === nextUseBrake,
    );
    if (selectedAction.relativeAngleDeg !== undefined) {
      return (
        candidates.find((a) => a.relativeAngleDeg === selectedAction.relativeAngleDeg) ?? null
      );
    }
    if (selectedAction.direction !== undefined) {
      return candidates.find((a) => a.direction === selectedAction.direction) ?? null;
    }
    return null;
  }

  function handleSelectGear(gear: number) {
    const canBrakeInNextGear = moveActions.some(
      (a) => a.gear === gear && a.useBrake === true,
    );
    const nextUseBrake = useBrake && canBrakeInNextGear;
    const preserved = findMatchingMoveAction(gear, nextUseBrake);
    setSelectedGear(gear);
    setUseBrake(nextUseBrake);
    setSelectedActionId(preserved ? preserved.actionId : null);
    publishIntent(preserved ? preserved.actionId : null);
  }

  function handleToggleBrake() {
    if (!canBrakeForSelectedGear || selectedGear === null) return;
    const nextUseBrake = !useBrake;
    const preserved = findMatchingMoveAction(selectedGear, nextUseBrake);
    setUseBrake(nextUseBrake);
    setSelectedActionId(preserved ? preserved.actionId : null);
    publishIntent(preserved ? preserved.actionId : null);
  }

  function handleSelectDirection(action: AvailableAction) {
    setSelectedActionId(action.actionId);
    setErrorMsg(null);
    publishIntent(action.actionId);
  }

  async function submitAction(payload: PilotActionPayload) {
    if (!session || !room) return;
    setBusy(true);
    setErrorMsg(null);
    setStatusMsg(null);
    try {
      const res = await client.submitPilotAction(session.token, room.seq, payload);
      setRoom(res.room);
      setSelectedActionId(null);
    } catch (err) {
      setErrorMsg(
        err instanceof ApiError ? err.message : 'Não foi possível enviar sua jogada.',
      );
    } finally {
      setBusy(false);
    }
  }

  async function handleJoin(e: React.FormEvent) {
    e.preventDefault();
    if (!selectedColor) {
      setErrorMsg('Escolha uma Equipe disponível para entrar na Sala.');
      return;
    }
    setBusy(true);
    setErrorMsg(null);
    setStatusMsg(null);
    try {
      const res = await client.joinSession({ name: nameInput.trim(), color: selectedColor });
      const nextSession: SavedPilotSession = { pilotId: res.pilotId, token: res.token };
      saveSession(nextSession);
      setSession(nextSession);
      setSelf({
        pilotId: res.pilot.id,
        name: res.pilot.name,
        color: res.pilot.color,
        connected: res.pilot.connected,
      });
      setNameInput(res.pilot.name);
      setSelectedColor(res.pilot.color);
      initializedFormRef.current = true;
      setStatusMsg('Você entrou na Sala!');
    } catch (err) {
      setErrorMsg(err instanceof ApiError ? err.message : 'Falha ao entrar na Sala.');
    } finally {
      setBusy(false);
    }
  }

  async function handleSaveProfile(e: React.FormEvent) {
    e.preventDefault();
    if (!session || !selectedColor) return;
    setBusy(true);
    setErrorMsg(null);
    setStatusMsg(null);
    try {
      const updated = await client.updatePilotProfile(session.token, {
        name: nameInput.trim(),
        color: selectedColor,
      });
      setSelf({
        pilotId: updated.id,
        name: updated.name,
        color: updated.color,
        connected: updated.connected,
      });
      setNameInput(updated.name);
      setSelectedColor(updated.color);
      setStatusMsg('Perfil atualizado no Lobby.');
    } catch (err) {
      setErrorMsg(
        err instanceof ApiError ? err.message : 'Não foi possível atualizar seu perfil.',
      );
    } finally {
      setBusy(false);
    }
  }

  async function handleClaimSeat(pilotId: string) {
    setBusy(true);
    setErrorMsg(null);
    setStatusMsg(null);
    try {
      const res = await client.claimSeat(pilotId);
      const nextSession: SavedPilotSession = { pilotId: res.pilotId, token: res.token };
      saveSession(nextSession);
      setSession(nextSession);
      setSelf({
        pilotId: res.pilot.id,
        name: res.pilot.name,
        color: res.pilot.color,
        connected: res.pilot.connected,
      });
      setNameInput(res.pilot.name);
      setSelectedColor(res.pilot.color);
      initializedFormRef.current = true;
      setStatusMsg(`Assento reivindicado: ${res.pilot.name}!`);
    } catch (err) {
      setErrorMsg(err instanceof ApiError ? err.message : 'Não foi possível reivindicar este assento.');
    } finally {
      setBusy(false);
    }
  }

  async function handleUnlink() {
    if (!session) return;
    setBusy(true);
    setErrorMsg(null);
    setStatusMsg(null);
    try {
      await client.deleteSession(session.token);
    } catch {
      // Clear local session even if token was already invalidated server-side.
    } finally {
      clearSavedSession();
      setSession(null);
      setSelf(null);
      setAvailableActions([]);
      setNameInput('');
      initializedFormRef.current = false;
      setBusy(false);
    }
  }

  const isLateVisitor =
    room !== null &&
    room.phase !== 'lobby' &&
    room.phase !== 'seat_claim' &&
    room.phase !== 'finished' &&
    !self;
  const selfColor = self ? getEquipe(self.color) : null;
  const showWearTracks =
    myCar !== null &&
    room !== null &&
    room.phase !== 'lobby' &&
    room.phase !== 'seat_claim';
  const activePilotCar = race?.cars.find((c) => c.pilotId === race.activePilotId) ?? null;

  return (
    <div className="vc-bg flex min-h-dvh flex-col text-slate-50">
      {/* Cabeçalho Compacto (Variante C — Painel Grow Clássico) */}
      <header className="flex shrink-0 items-center justify-between gap-2 border-b-2 border-[#dc2626] bg-[#0a1f3d] px-3 py-2">
        <div className="flex min-w-0 items-center gap-2">
          {selfColor ? (
            <span
              className="inline-block h-3.5 w-3.5 shrink-0 rounded-full border border-white"
              style={{ backgroundColor: selfColor.hex }}
            />
          ) : (
            <span className="rounded bg-red-600 px-1.5 py-0.5 text-[10px] font-black tracking-wider text-white">
              F-1
            </span>
          )}
          <div className="min-w-0">
            <div className="truncate text-[13px] leading-tight font-bold text-white">
              {self ? self.name : 'Painel de Controle'}
            </div>
            {myCar && room && (
              <div className="font-mono-tabular text-[11px] leading-tight font-bold text-blue-300">
                P{myCar.position} · V{myCar.lap}/{room.settings.totalLaps}
              </div>
            )}
          </div>
        </div>

        <div className="flex shrink-0 items-center gap-1.5">
          {race && myCar && race.weather.currentWeather && (
            <span
              title={
                myCar.tireMismatch
                  ? 'Pneu inadequado ao clima atual (VL-1)'
                  : `Clima: ${formatWeatherName(race.weather.currentWeather)}`
              }
              className={`rounded-full border px-2 py-0.5 text-[11px] font-bold ${
                myCar.tireMismatch
                  ? 'border-red-400 bg-red-950/80 text-red-200'
                  : 'border-sky-400/50 bg-[#0f2940] text-sky-100'
              }`}
            >
              {race.weather.currentWeather === 'rain' ? '🌧️' : '☀️'}
            </span>
          )}
          {myCar && (
            <span
              title={myCar.reserveCar ? 'Carro Reserva disponível' : 'Sem Carro Reserva'}
              className={`font-mono-tabular rounded-full px-1.5 py-0.5 text-[11px] font-bold ${
                myCar.reserveCar
                  ? 'bg-emerald-500/20 text-emerald-300'
                  : 'bg-slate-700/80 text-slate-400'
              }`}
            >
              🛡️{myCar.reserveCar ? '1' : '0'}
            </span>
          )}
          <span
            className={`rounded-full px-2 py-0.5 text-[10px] font-bold ${
              shutdownMsg
                ? 'bg-red-500/25 text-red-200'
                : connState === 'connected'
                  ? 'bg-emerald-500/20 text-emerald-300'
                  : 'bg-amber-500/20 text-amber-200'
            }`}
          >
            {shutdownMsg
              ? 'Encerrado'
              : connState === 'connected'
                ? 'Conectado'
                : connState === 'reconnecting'
                  ? 'Reconectando...'
                  : 'Conectando...'}
          </span>
          <div className="relative">
            <button
              type="button"
              aria-label="Ajuda e documentação"
              aria-expanded={helpOpen}
              onClick={() => setHelpOpen((v) => !v)}
              className="flex h-6 w-6 items-center justify-center rounded-full border border-sky-400/50 bg-[#0f2940] text-[11px] font-black text-sky-200 hover:bg-sky-900"
            >
              ?
            </button>
            {helpOpen && (
              <nav
                aria-label="Menu de ajuda"
                className="absolute right-0 z-30 mt-1.5 w-48 rounded-xl border border-sky-400/50 bg-[#0a1f3d] p-2 text-xs shadow-2xl"
              >
                <a
                  href="/about"
                  className="block rounded-lg px-2.5 py-1.5 font-semibold text-slate-100 hover:bg-sky-900/70"
                >
                  Regras F-1 & Glossário
                </a>
                <a
                  href="/guide"
                  className="block rounded-lg px-2.5 py-1.5 font-semibold text-slate-100 hover:bg-sky-900/70"
                >
                  Guia da Sala
                </a>
                <a
                  href="/create"
                  className="block rounded-lg px-2.5 py-1.5 font-semibold text-slate-100 hover:bg-sky-900/70"
                >
                  Criar Pistas e Interfaces
                </a>
              </nav>
            )}
          </div>
        </div>
      </header>

      {/* 4 Trilhas de Pinos SEMPRE visíveis no topo durante a corrida (Variante C) */}
      {showWearTracks && myCar && (
        <div className="mx-auto w-full max-w-md shrink-0">
          <WearTracksBar wear={myCar.wear} tireType={myCar.tireType} carColor={myCar.color} />
        </div>
      )}

      {shutdownMsg && (
        <div
          role="alert"
          className="mx-auto mt-2 w-full max-w-md px-3"
        >
          <div className="rounded-xl border border-amber-400 bg-amber-950/90 p-3 text-sm text-amber-100">
            {shutdownMsg}
          </div>
        </div>
      )}

      {undoBanner && (
        <div role="status" className="mx-auto mt-1.5 w-full max-w-md px-3">
          <div className="flex items-center justify-between gap-2 rounded-lg border border-amber-400/70 bg-amber-950/90 px-3 py-1.5 text-xs font-bold text-amber-100">
            <span>{undoBanner}</span>
            <button
              type="button"
              onClick={() => setUndoBanner(null)}
              aria-label="Fechar aviso de Desfazer"
              className="shrink-0 rounded px-1.5 py-0.5 text-[10px] text-amber-200 hover:bg-amber-900"
            >
              ✕
            </button>
          </div>
        </div>
      )}

      {errorMsg && room && room.phase !== 'lobby' && (
        <div role="alert" className="mx-auto mt-1 w-full max-w-md px-3">
          <p className="rounded-lg border border-red-400/50 bg-red-950/80 px-3 py-1.5 text-xs font-semibold text-red-200">
            {errorMsg}
          </p>
        </div>
      )}

      {/* Corpo principal conforme fase da Sala */}
      {claimingTransfer ? (
        <main className="mx-auto flex w-full max-w-md flex-1 flex-col items-center justify-center p-4">
          <section className="w-full rounded-2xl border border-sky-400/40 bg-[#091529]/90 p-6 text-center shadow-xl">
            <h1 className="text-lg font-black text-white">Assumindo carro...</h1>
            <p className="mt-2 text-xs text-blue-200">
              Validando código de transferência de uso único com a Sala.
            </p>
          </section>
        </main>
      ) : isLateVisitor ? (
        <main className="mx-auto flex w-full max-w-md flex-1 flex-col gap-4 p-4">
          <section className="flex flex-col items-center gap-4 rounded-2xl border border-white/15 bg-[#091529]/85 p-6 text-center shadow-xl">
            <h1 className="text-xl font-black text-white">Corrida em andamento</h1>
            <p className="text-sm text-blue-100">
              A Sala já iniciou a prova e não está mais recebendo novos Pilotos. Você pode
              acompanhar a corrida ao vivo pelo Tabuleiro.
            </p>
            <a
              href="/"
              className="w-full rounded-xl bg-blue-600 px-4 py-3 text-center text-sm font-bold text-white hover:bg-blue-500"
            >
              Abrir Tabuleiro
            </a>
          </section>
        </main>
      ) : room && race && room.phase === 'seat_claim' ? (
        <main className="mx-auto flex w-full max-w-md flex-1 flex-col gap-3 p-4">
          <section className="flex flex-col gap-3 rounded-2xl border-2 border-sky-400/60 bg-[#091529]/90 p-5 shadow-xl">
            <div className="text-center">
              <span className="rounded-full bg-sky-500/20 px-3 py-0.5 text-[10px] font-black tracking-wider text-sky-300 uppercase">
                Partida Carregada
              </span>
              <h1 className="mt-1.5 text-xl font-black text-white">Retomada de Assentos</h1>
              <p className="mt-1 text-xs text-blue-200">
                {room.trackName} · Volta {race.leaderLap}/{room.settings.totalLaps} ·{' '}
                {formatWeatherName(race.weather.currentWeather)}
              </p>
              <p className="mt-0.5 text-[11px] text-blue-300/75">
                Pista, configurações, nomes e Equipes estão em modo somente leitura.
              </p>
            </div>

            {statusMsg && (
              <p
                role="status"
                className="rounded-lg border border-emerald-400/50 bg-emerald-950/70 px-3 py-2 text-xs font-semibold text-emerald-200"
              >
                {statusMsg}
              </p>
            )}

            {self ? (
              <div className="flex flex-col gap-3 rounded-xl border border-emerald-400/60 bg-emerald-950/40 p-4 text-center">
                <div className="text-xs font-black tracking-wider text-emerald-300 uppercase">
                  Assento reivindicado
                </div>
                <div className="flex items-center justify-center gap-2 text-base font-black text-white">
                  {selfColor && (
                    <span
                      className="h-4 w-4 rounded-full border border-white"
                      style={{ backgroundColor: selfColor.hex }}
                    />
                  )}
                  <span>{self.name}</span>
                  {selfColor && (
                    <span className="text-xs font-normal text-blue-200">· {selfColor.equipeName}</span>
                  )}
                </div>
                <p className="text-xs text-blue-100">
                  Aguarde os demais Pilotos reivindicarem seus carros e o Anfitrião clicar em{' '}
                  <strong>Retomar Corrida</strong>.
                </p>
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => void handleUnlink()}
                  className="rounded-lg border border-red-400/50 bg-red-950/60 px-3 py-2 text-xs font-bold text-red-200 hover:bg-red-900/60"
                >
                  Desvincular assento
                </button>
              </div>
            ) : (
              <div className="flex flex-col gap-2">
                <h2 className="text-xs font-bold tracking-wider text-sky-300 uppercase">
                  Escolha seu carro ativo
                </h2>
                {race.cars
                  .filter((car) => car.status !== 'finished' && car.status !== 'abandoned')
                  .map((car) => {
                    const pilot = room.pilots.find((p) => p.id === car.pilotId);
                    const claimed = pilot?.seatClaimed === true;
                    const spec = getEquipe(car.color);
                    return (
                      <div
                        key={car.pilotId}
                        className="flex items-center justify-between gap-2 rounded-xl border border-slate-700 bg-[#0d2244]/90 px-3 py-2.5"
                      >
                        <div className="flex items-center gap-2.5">
                          <span
                            className="h-4 w-4 shrink-0 rounded-full border border-white"
                            style={{ backgroundColor: spec.hex }}
                          />
                          <div>
                            <div className="text-sm font-extrabold text-white">{pilotEquipeLabel(car.name, car.color)}</div>
                            <div className="font-mono-tabular text-[11px] text-blue-200">
                              P{car.position} · V{car.lap}/{room.settings.totalLaps} ·{' '}
                              {formatGear(car.gear)}
                            </div>
                          </div>
                        </div>
                        {claimed ? (
                          <span className="rounded-full bg-emerald-500/20 px-2.5 py-1 text-[11px] font-bold text-emerald-300">
                            Já reivindicado
                          </span>
                        ) : (
                          <button
                            type="button"
                            disabled={busy}
                            onClick={() => void handleClaimSeat(car.pilotId)}
                            className="rounded-lg bg-emerald-600 px-3 py-1.5 text-xs font-black text-white hover:bg-emerald-500 disabled:opacity-50"
                          >
                            Reivindicar {car.name}
                          </button>
                        )}
                      </div>
                    );
                  })}
              </div>
            )}

            {race.cars.some((c) => c.status === 'finished' || c.status === 'abandoned') && (
              <div className="mt-1 border-t border-slate-700/70 pt-3">
                <h2 className="mb-1.5 text-[11px] font-bold tracking-wider text-slate-400 uppercase">
                  Carros finalizados / em Abandono (informativo)
                </h2>
                <ul className="space-y-1">
                  {race.cars
                    .filter((c) => c.status === 'finished' || c.status === 'abandoned')
                    .map((car) => {
                      const spec = getEquipe(car.color);
                      return (
                        <li
                          key={car.pilotId}
                          className="flex items-center justify-between rounded-lg bg-[#0d2244]/50 px-3 py-1.5 text-xs text-slate-300 opacity-75"
                        >
                          <div className="flex items-center gap-2">
                            <span
                              className="h-3 w-3 rounded-full border border-white/60"
                              style={{ backgroundColor: spec.hex }}
                            />
                            <span className="font-bold">{pilotEquipeLabel(car.name, car.color)}</span>
                          </div>
                          <span className="text-[11px] font-semibold">
                            {car.status === 'abandoned' ? 'Abandono' : 'Finalizou'}
                          </span>
                        </li>
                      );
                    })}
                </ul>
              </div>
            )}
          </section>
        </main>
      ) : room && race && myCar && room.phase === 'paused' ? (
        <main className="mx-auto flex w-full max-w-md flex-col p-4">
          <section className="w-full rounded-2xl border-2 border-amber-400/70 bg-[#091529]/90 p-6 text-center shadow-xl">
            <div className="text-3xl" aria-hidden="true">
              ⏸️
            </div>
            <h1 className="mt-2 text-xl font-black text-amber-200">Corrida Pausada</h1>
            <p className="mt-2 text-xs text-blue-100">
              Os comandos estão temporariamente bloqueados. Aguarde o Anfitrião retomar a corrida.
            </p>
            <p className="mt-3 text-[11px] text-blue-200/75">
              Suas 4 trilhas de desgaste acima permanecem visíveis para consulta.
            </p>
          </section>
        </main>
      ) : room && race && myCar && room.phase === 'starting' ? (
        <main className="mx-auto flex w-full max-w-md flex-col">
          <LaunchScreens
            race={race}
            myCar={myCar}
            isMyTurn={isMyTurn}
            busy={busy}
            onChooseTire={(tireType) => void submitAction({ type: 'choose_tire', tireType })}
            onRollLaunch={() => void submitAction({ type: 'roll_launch' })}
          />
        </main>
      ) : room && race && myCar && room.phase === 'racing' ? (
        <div className="mx-auto flex w-full max-w-md flex-col">
          {isMyTurn ? (
            <>
              <main className="flex flex-col gap-2 px-2.5 py-1.5">
                <div className="flex items-center justify-between rounded-lg bg-emerald-600/25 px-2.5 py-1 text-[11px] font-black text-emerald-200">
                  <span>● SUA VEZ DE PILOTAR</span>
                  <span className="font-mono-tabular">
                    Atual: {formatGear(myCar.gear)} · VL {formatGear(myCar.vl)}
                  </span>
                </div>

                {isPitStopMode ? (
                  <PitStopControls
                    car={myCar}
                    weather={race.weather.currentWeather}
                    actions={availableActions}
                    selectedActionId={selectedActionId}
                    busy={busy}
                    pitFeedback={pitFeedback}
                    onSelectAction={handleSelectDirection}
                    onRequestRelease={(relAct) => {
                      void submitAction({
                        type: 'pit_request_release',
                        actionId: relAct.actionId,
                        direction: relAct.pitExitBlocked ? undefined : relAct.direction,
                      });
                    }}
                  />
                ) : recoveryMode ? (
                  <RecoveryControls
                    mode={recoveryMode}
                    actions={recoveryActions}
                    selectedActionId={selectedActionId}
                    onSelectAction={handleSelectDirection}
                  />
                ) : (
                  <>
                    {myCar.status === 'pit' && (
                      <div className="rounded-lg border border-purple-400/60 bg-purple-950/60 px-2.5 py-1 text-[11px] font-bold text-purple-200">
                        🔧 Nos Boxes — reduza até PM para iniciar o Pit-Stop (proibido subir marcha)
                      </div>
                    )}
                    <GearArcSvg
                      currentGear={myCar.gear}
                      selectedGear={selectedGear}
                      legalGears={legalGears}
                      vl={myCar.vl}
                      limiterGear={myCar.limiterGear}
                      carColor={myCar.color}
                      canBrake={canBrakeForSelectedGear}
                      useBrake={useBrake}
                      onSelectGear={handleSelectGear}
                      onToggleBrake={handleToggleBrake}
                    />

                    <DirectionFan
                      actionsForGear={actionsForSelectedGear}
                      selectedActionId={selectedActionId}
                      onSelectAction={handleSelectDirection}
                    />
                  </>
                )}
              </main>

              <SlideToConfirm
                selectedAction={selectedAction}
                busy={busy}
                onConfirm={(act) => {
                  if (act.type === 'move' && act.gear !== undefined && act.direction !== undefined) {
                    void submitAction({
                      type: 'move',
                      actionId: act.actionId,
                      gear: act.gear,
                      direction: act.direction,
                      useBrake: Boolean(act.useBrake),
                    });
                  } else if (act.type === 'oil_straighten' && act.direction !== undefined) {
                    void submitAction({
                      type: 'oil_straighten',
                      actionId: act.actionId,
                      direction: act.direction,
                    });
                  } else if (act.type === 'gravel_return') {
                    void submitAction({
                      type: 'gravel_return',
                      actionId: act.actionId,
                      destination: act.destination,
                    });
                  } else if (act.type === 'pit_repair' && act.repairTrack) {
                    void submitAction({
                      type: 'pit_repair',
                      actionId: act.actionId,
                      repairTrack: act.repairTrack,
                      tireType:
                        act.tireType === 'slick' || act.tireType === 'rain'
                          ? act.tireType
                          : undefined,
                    });
                  } else if (
                    act.type === 'pit_change_tire' &&
                    (act.tireType === 'slick' || act.tireType === 'rain')
                  ) {
                    void submitAction({
                      type: 'pit_change_tire',
                      actionId: act.actionId,
                      tireType: act.tireType,
                    });
                  } else if (act.type === 'stay_stopped') {
                    void submitAction({
                      type: 'stay_stopped',
                      actionId: act.actionId,
                    });
                  }
                }}
              />
            </>
          ) : (
            <main className="flex flex-col p-4">
              <div className="w-full rounded-2xl border border-white/15 bg-[#091529]/85 p-5 text-center shadow-xl">
                <div className="text-3xl" aria-hidden="true">
                  ⏳
                </div>
                <h1 className="mt-2 text-lg font-black text-white">
                  {myCar.status === 'finished'
                    ? `Você cruzou a Linha de Chegada em P${myCar.position}!`
                    : myCar.status === 'abandoned'
                      ? 'Seu carro sofreu Abandono'
                      : `Vez de ${activePilotCar?.name ?? 'outro Piloto'}`}
                </h1>
                {activePilotCar && myCar.status !== 'finished' && myCar.status !== 'abandoned' && (
                  <p className="mt-1 text-xs font-semibold text-blue-200">
                    P{activePilotCar.position} · Marcha {formatGear(activePilotCar.gear)} · Volta{' '}
                    {activePilotCar.lap}/{room.settings.totalLaps}
                  </p>
                )}
                <p className="mt-3 text-xs text-blue-200/80">
                  Suas 4 trilhas de pinos acima continuam atualizadas em tempo real.
                </p>
              </div>
            </main>
          )}
        </div>
      ) : room && race && room.phase === 'finished' ? (
        <main className="mx-auto flex w-full max-w-md flex-1 flex-col gap-3 p-4">
          <section className="rounded-2xl border border-amber-400/50 bg-[#091529]/90 p-5 text-center shadow-xl">
            <div className="text-3xl" aria-hidden="true">
              🏁
            </div>
            <h1 className="mt-1 text-xl font-black text-white">Corrida Encerrada</h1>
            <p className="mt-1 text-sm font-bold text-amber-300">
              {myCar
                ? `Você terminou em P${myCar.position}!`
                : 'Classificação final em modo somente leitura'}
            </p>
            <ol className="mt-4 space-y-1.5 text-left">
              {race.standings.map((st) => {
                const spec = getEquipe(st.color);
                return (
                  <li
                    key={st.pilotId}
                    className={`flex items-center justify-between rounded-lg px-3 py-2 text-xs ${
                      myCar && st.pilotId === myCar.pilotId
                        ? 'border border-amber-400 bg-amber-950/35'
                        : 'bg-[#0d2244]/80'
                    }`}
                  >
                    <div className="flex items-center gap-2">
                      <span className="font-mono-tabular font-black text-amber-300">
                        P{st.position}
                      </span>
                      <span
                        className="h-3 w-3 rounded-full border border-white/80"
                        style={{ backgroundColor: spec.hex }}
                      />
                      <span className="font-bold text-white">{pilotEquipeLabel(st.name, st.color)}</span>
                    </div>
                    <span className="font-mono-tabular text-blue-200">
                      {st.status === 'abandoned'
                        ? 'Abandono'
                        : `${st.lap}/${room.settings.totalLaps} voltas`}
                    </span>
                  </li>
                );
              })}
            </ol>
          </section>
        </main>
      ) : (
        /* Lobby View */
        <main className="mx-auto flex w-full max-w-md flex-1 flex-col gap-4 p-4">
          <section className="flex flex-col gap-4 rounded-2xl border border-white/15 bg-[#091529]/85 p-4 shadow-xl">
            <div>
              <h1 className="text-lg font-black text-white">
                {self ? 'Seu carro no Lobby' : 'Entrar na Sala'}
              </h1>
              <p className="text-xs text-blue-200">
                {self
                  ? 'Você pode ajustar seu nome ou Equipe enquanto a Sala estiver no Lobby.'
                  : 'Informe seu nome e escolha uma das Equipes exclusivas.'}
              </p>
            </div>

            <form
              onSubmit={self ? handleSaveProfile : handleJoin}
              className="flex flex-col gap-4"
            >
              <label className="flex flex-col gap-1.5 text-xs font-semibold text-blue-100">
                <span>Nome do Piloto</span>
                <input
                  type="text"
                  required
                  minLength={1}
                  maxLength={24}
                  placeholder="Ex.: Ayrton"
                  value={nameInput}
                  onChange={(e) => setNameInput(e.target.value)}
                  className="rounded-xl border border-blue-300/30 bg-[#0d2244] px-3 py-2.5 text-sm font-semibold text-white placeholder:text-blue-300/40 focus:border-blue-400 focus:outline-none"
                />
              </label>

              <div>
                <div id="equipe-picker-label" className="mb-1.5 text-xs font-semibold text-blue-100">
                  Equipe
                </div>
                <div role="group" aria-labelledby="equipe-picker-label" className="grid grid-cols-3 gap-2">
                  {EQUIPES.map((c) => {
                    const taken = takenColors.has(c.id);
                    const selected = selectedColor === c.id;
                    return (
                      <button
                        key={c.id}
                        type="button"
                        disabled={taken || busy}
                        onClick={() => setSelectedColor(c.id)}
                        aria-pressed={selected}
                        aria-label={c.equipeName}
                        title={`${c.equipeName} (${c.colorName})`}
                        className={`relative flex flex-col items-center justify-center gap-1 rounded-xl border-2 px-2 py-2.5 text-xs font-extrabold transition ${
                          selected
                            ? 'border-white ring-2 ring-blue-400'
                            : 'border-transparent'
                        } ${taken ? 'cursor-not-allowed opacity-35 line-through' : ''}`}
                        style={{ backgroundColor: c.hex, color: c.text }}
                      >
                        <span>{c.equipeName}</span>
                        {taken && <span className="text-[10px] font-semibold">Ocupada</span>}
                      </button>
                    );
                  })}
                </div>
              </div>

              {errorMsg && (
                <p
                  role="alert"
                  className="rounded-lg border border-red-400/50 bg-red-950/70 px-3 py-2 text-xs font-semibold text-red-200"
                >
                  {errorMsg}
                </p>
              )}

              {statusMsg && (
                <p className="rounded-lg border border-emerald-400/50 bg-emerald-950/70 px-3 py-2 text-xs font-semibold text-emerald-200">
                  {statusMsg}
                </p>
              )}

              <button
                type="submit"
                disabled={busy || !nameInput.trim() || !selectedColor}
                className="rounded-xl bg-emerald-600 px-4 py-3 text-sm font-black tracking-wide text-white hover:bg-emerald-500 disabled:opacity-50"
              >
                {self ? 'Salvar alterações' : 'Entrar na Sala'}
              </button>
            </form>

            {self && (
              <button
                type="button"
                disabled={busy}
                onClick={handleUnlink}
                className="rounded-xl border border-red-400/50 bg-red-950/50 px-4 py-2.5 text-xs font-bold text-red-200 hover:bg-red-900/60"
              >
                Desvincular aparelho
              </button>
            )}
          </section>

          {/* Lista da Sala no celular */}
          {room && (
            <section className="rounded-2xl border border-white/10 bg-[#091529]/70 p-4">
              <h2 className="mb-2 text-xs font-bold tracking-wider text-blue-300 uppercase">
                Pilotos na Sala ({room.pilots.length}/6)
              </h2>
              {room.pilots.length === 0 ? (
                <p className="text-xs text-blue-200/70">Nenhum Piloto conectado ainda.</p>
              ) : (
                <ul className="space-y-1.5">
                  {room.pilots.map((p) => {
                    const spec = getEquipe(p.color);
                    return (
                      <li
                        key={p.id}
                        className="flex items-center justify-between rounded-lg bg-[#0d2244]/80 px-2.5 py-1.5 text-xs"
                      >
                        <div className="flex items-center gap-2">
                          <span
                            className="h-3 w-3 rounded-full border border-white/80"
                            style={{ backgroundColor: spec.hex }}
                          />
                          <span className="font-bold text-white">
                            {pilotEquipeLabel(p.name, p.color)}
                            {self?.pilotId === p.id ? ' (você)' : ''}
                          </span>
                        </div>
                        <span
                          className={
                            p.connected ? 'text-emerald-300' : 'text-amber-300'
                          }
                        >
                          {p.connected ? 'Conectado' : 'Desconectado'}
                        </span>
                      </li>
                    );
                  })}
                </ul>
              )}
            </section>
          )}

          <footer className="mt-auto flex items-center justify-center gap-4 pt-2 text-xs text-blue-200/70">
            <a href="/" className="hover:text-white">
              Tabuleiro
            </a>
            <a href="/about" className="hover:text-white">
              Regras
            </a>
            <a href="/guide" className="hover:text-white">
              Ajuda
            </a>
          </footer>
        </main>
      )}
    </div>
  );
}

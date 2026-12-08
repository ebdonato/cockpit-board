import { useEffect, useMemo, useRef, useState } from 'react';
import {
  ApiError,
  CockpitClient,
  CockpitSocket,
  applyPresenceUpdate,
  clearSavedSession,
  loadSavedSession,
  saveSession,
  type ConnectionState,
  type SavedPilotSession,
} from '../shared/client';
import { CAR_COLORS, getCarColorSpec } from '../shared/colors';
import type { CarColor, PilotView, RoomSnapshot, WsServerFrame } from '../shared/protocol';

export interface ControllerAppProps {
  client?: CockpitClient;
  wsUrl?: string;
  webSocketFactory?: (url: string) => WebSocket;
}

export function ControllerApp({
  client: providedClient,
  wsUrl,
  webSocketFactory,
}: ControllerAppProps) {
  const client = useMemo(() => providedClient ?? new CockpitClient(), [providedClient]);

  const [session, setSession] = useState<SavedPilotSession | null>(() => loadSavedSession());
  const [room, setRoom] = useState<RoomSnapshot | null>(null);
  const [self, setSelf] = useState<PilotView | null>(null);
  const [connState, setConnState] = useState<ConnectionState>('connecting');
  const [nameInput, setNameInput] = useState('');
  const [selectedColor, setSelectedColor] = useState<CarColor | null>(null);
  const [busy, setBusy] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const [statusMsg, setStatusMsg] = useState<string | null>(null);
  const [shutdownMsg, setShutdownMsg] = useState<string | null>(null);

  const socketRef = useRef<CockpitSocket | null>(null);
  const initializedFormRef = useRef(false);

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
        } else if (frame.type === 'error' && frame.error.code === 'UNAUTHORIZED') {
          clearSavedSession();
          setSession(null);
          setSelf(null);
          initializedFormRef.current = false;
          setErrorMsg(frame.error.message);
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
  }, [session?.token, webSocketFactory, wsUrl]);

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
      const firstFree = CAR_COLORS.find((c) => !takenColors.has(c.id));
      setSelectedColor(firstFree ? firstFree.id : null);
    }
  }, [self, selectedColor, takenColors]);

  async function handleJoin(e: React.FormEvent) {
    e.preventDefault();
    if (!selectedColor) {
      setErrorMsg('Escolha uma cor disponível para entrar na Sala.');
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
      setNameInput('');
      initializedFormRef.current = false;
      setBusy(false);
    }
  }

  const isLateVisitor = room !== null && room.phase !== 'lobby' && !self;
  const selfColor = self ? getCarColorSpec(self.color) : null;

  return (
    <div className="vc-bg flex min-h-screen flex-col text-slate-50">
      {/* Cabeçalho Compacto (Variante C — Painel Grow Clássico) */}
      <header className="flex items-center justify-between gap-2 border-b-2 border-[#dc2626] bg-[#0a1f3d] px-3 py-2.5">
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
          <span className="truncate text-sm font-bold text-white">
            {self ? self.name : 'Painel de Controle'}
          </span>
        </div>

        <span
          className={`rounded-full px-2 py-0.5 text-[11px] font-bold ${
            connState === 'connected'
              ? 'bg-emerald-500/20 text-emerald-300'
              : 'bg-amber-500/20 text-amber-200'
          }`}
        >
          {connState === 'connected'
            ? 'Conectado'
            : connState === 'reconnecting'
              ? 'Reconectando...'
              : 'Conectando...'}
        </span>
      </header>

      <main className="mx-auto flex w-full max-w-md flex-1 flex-col gap-4 p-4">
        {shutdownMsg && (
          <div
            role="alert"
            className="rounded-xl border border-amber-400 bg-amber-950/90 p-3 text-sm text-amber-100"
          >
            {shutdownMsg}
          </div>
        )}

        {isLateVisitor ? (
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
        ) : (
          <section className="flex flex-col gap-4 rounded-2xl border border-white/15 bg-[#091529]/85 p-4 shadow-xl">
            <div>
              <h1 className="text-lg font-black text-white">
                {self ? 'Seu carro no Lobby' : 'Entrar na Sala'}
              </h1>
              <p className="text-xs text-blue-200">
                {self
                  ? 'Você pode ajustar seu nome ou cor enquanto a Sala estiver no Lobby.'
                  : 'Informe seu nome e escolha uma das 6 cores exclusivas.'}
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
                <div className="mb-1.5 text-xs font-semibold text-blue-100">Cor do carro</div>
                <div className="grid grid-cols-3 gap-2">
                  {CAR_COLORS.map((c) => {
                    const taken = takenColors.has(c.id);
                    const selected = selectedColor === c.id;
                    return (
                      <button
                        key={c.id}
                        type="button"
                        disabled={taken || busy}
                        onClick={() => setSelectedColor(c.id)}
                        aria-pressed={selected}
                        className={`relative flex flex-col items-center justify-center gap-1 rounded-xl border-2 px-2 py-2.5 text-xs font-extrabold transition ${
                          selected
                            ? 'border-white ring-2 ring-blue-400'
                            : 'border-transparent'
                        } ${taken ? 'cursor-not-allowed opacity-35 line-through' : ''}`}
                        style={{ backgroundColor: c.hex, color: c.text }}
                      >
                        <span>{c.name}</span>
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
        )}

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
                  const spec = getCarColorSpec(p.color);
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
                          {p.name}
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
    </div>
  );
}

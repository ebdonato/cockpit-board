import type { ChangeEvent, FormEvent, RefObject } from 'react';
import { getCarColorSpec, pilotEquipeLabel } from '../shared/colors';
import { RoomSettingsForm } from '../host/RoomSettingsForm';
import type { PendingHostConfirm } from '../shared/hostHelpers';
import type {
  AutosaveStatus,
  HostExtras,
  HostNetworkResponse,
  HostTracksResponse,
  RoomSettings,
  RoomSnapshot,
  TrackValidationError,
} from '../shared/protocol';

export interface HostRibbonProps {
  room: RoomSnapshot | null;
  draftSettings: RoomSettings;
  hostTracks: HostTracksResponse | null;
  hostExtras: HostExtras;
  autosaveStatus: AutosaveStatus | null;
  networkInfo: HostNetworkResponse | null;
  integrityWarning: string | null;
  hostBusy: boolean;
  hostFeedback: string | null;
  hostError: string | null;
  uploadErrors: TrackValidationError[];
  ribbonConfirm: PendingHostConfirm;
  shutdownMsg: string | null;
  isRaceActive: boolean;
  fileInputRef: RefObject<HTMLInputElement | null>;
  saveFileInputRef: RefObject<HTMLInputElement | null>;
  onDraftSettingsChange: (next: RoomSettings) => void;
  onApplySettings: (e: FormEvent) => void;
  onSelectTrack: (trackId: string) => void;
  onUploadTrackFile: (e: ChangeEvent<HTMLInputElement>) => void;
  onRefreshTracks: () => void;
  onPauseRace: () => void;
  onResumeRace: () => void;
  onUndo: () => void;
  onNewRaceSameGroup: () => void;
  onExportSave: () => void;
  onSelectSaveFile: (e: ChangeEvent<HTMLInputElement>) => void;
  onCreatePilotTransfer: (pilotId: string) => void;
  onSetRibbonConfirm: (confirm: PendingHostConfirm) => void;
  onConfirmRibbonAction: (confirm: NonNullable<PendingHostConfirm>) => void;
  onSelectNetwork: (val: string) => void;
  onRefreshNetwork: () => void;
  onDirectShutdown: () => void;
  onDismissIntegrityWarning: () => void;
}

export function HostRibbon({
  room,
  draftSettings,
  hostTracks,
  hostExtras,
  autosaveStatus,
  networkInfo,
  integrityWarning,
  hostBusy,
  hostFeedback,
  hostError,
  uploadErrors,
  ribbonConfirm,
  shutdownMsg,
  isRaceActive,
  fileInputRef,
  saveFileInputRef,
  onDraftSettingsChange,
  onApplySettings,
  onSelectTrack,
  onUploadTrackFile,
  onRefreshTracks,
  onPauseRace,
  onResumeRace,
  onUndo,
  onNewRaceSameGroup,
  onExportSave,
  onSelectSaveFile,
  onCreatePilotTransfer,
  onSetRibbonConfirm,
  onConfirmRibbonAction,
  onSelectNetwork,
  onRefreshNetwork,
  onDirectShutdown,
  onDismissIntegrityWarning,
}: HostRibbonProps) {
  const race = room?.race ?? null;

  return (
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
                      onClick={onResumeRace}
                      className="rounded-md bg-emerald-600 px-3 py-1.5 text-xs font-black text-white hover:bg-emerald-500"
                    >
                      ▶ Retomar Corrida
                    </button>
                  ) : (
                    <button
                      type="button"
                      disabled={hostBusy}
                      onClick={onPauseRace}
                      className="rounded-md bg-amber-600 px-3 py-1.5 text-xs font-black text-white hover:bg-amber-500"
                    >
                      ⏸️ Pausar Corrida
                    </button>
                  )}

                  <button
                    type="button"
                    disabled={hostBusy || !hostExtras.canUndo}
                    onClick={onUndo}
                    className="rounded-md border border-amber-400/60 bg-amber-950/60 px-3 py-1.5 text-xs font-bold text-amber-100 hover:bg-amber-900/70 disabled:cursor-not-allowed disabled:opacity-45"
                  >
                    ↩️ Desfazer ({hostExtras.undoDepth})
                  </button>

                  <button
                    type="button"
                    disabled={hostBusy}
                    onClick={() => onSetRibbonConfirm({ kind: 'finish_early' })}
                    className="rounded-md border border-sky-400/50 bg-sky-950/60 px-2.5 py-1.5 text-xs font-bold text-sky-100 hover:bg-sky-900/70"
                  >
                    Encerrar antecipadamente
                  </button>

                  <button
                    type="button"
                    disabled={hostBusy}
                    onClick={() => onSetRibbonConfirm({ kind: 'cancel' })}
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
                    onClick={onNewRaceSameGroup}
                    className="rounded-md bg-emerald-600 px-3 py-1.5 text-xs font-black text-white hover:bg-emerald-500"
                  >
                    Nova Corrida (mesmo grupo)
                  </button>
                  <button
                    type="button"
                    disabled={hostBusy}
                    onClick={() => onSetRibbonConfirm({ kind: 'reset' })}
                    className="rounded-md border border-red-500/50 bg-red-950/60 px-3 py-1.5 text-xs font-bold text-red-200 hover:bg-red-900/70"
                  >
                    Resetar Sala
                  </button>
                </>
              )}

              <button
                type="button"
                disabled={hostBusy}
                onClick={onExportSave}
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
                  onChange={onSelectSaveFile}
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
                onClick={() => onSetRibbonConfirm({ kind: 'shutdown' })}
                className="rounded-md border border-red-500/60 bg-red-950/70 px-2.5 py-1.5 text-xs font-bold text-red-200 hover:bg-red-900/80"
              >
                ⏻ Encerrar aplicativo
              </button>
            </div>

            {ribbonConfirm && (
              <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-400/70 bg-amber-950/75 px-3 py-2 text-xs text-amber-100">
                <span className="font-bold">
                  {ribbonConfirm.kind === 'finish_early' &&
                    'Confirmar encerramento antecipado (A-15)?'}
                  {ribbonConfirm.kind === 'cancel' && 'Confirmar cancelamento e retorno ao Lobby?'}
                  {ribbonConfirm.kind === 'reset' &&
                    'Confirmar reset total da Sala (desconecta todos)?'}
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
                  {ribbonConfirm.kind === 'shutdown' &&
                    (isRaceActive || room?.phase === 'seat_claim') && (
                      <button
                        type="button"
                        disabled={hostBusy}
                        onClick={onExportSave}
                        className="rounded border border-sky-400/70 bg-sky-900/80 px-2.5 py-1 text-[11px] font-black text-sky-100 hover:bg-sky-800"
                      >
                        💾 Exportar Arquivo de Partida
                      </button>
                    )}
                  <button
                    type="button"
                    onClick={() => onSetRibbonConfirm(null)}
                    className="rounded border border-slate-500 bg-slate-800 px-2.5 py-1 text-[11px] font-bold text-slate-200"
                  >
                    Voltar
                  </button>
                  <button
                    type="button"
                    disabled={hostBusy}
                    onClick={() => onConfirmRibbonAction(ribbonConfirm)}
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
                      <span className="font-bold text-white">
                        {pilotEquipeLabel(pilot.name, pilot.color)}
                      </span>
                      <button
                        type="button"
                        disabled={hostBusy}
                        onClick={() => onCreatePilotTransfer(pilot.id)}
                        className="rounded border border-sky-400/50 bg-sky-950/70 px-1.5 py-0.5 text-[10px] font-bold text-sky-100 hover:bg-sky-900"
                      >
                        Transferir
                      </button>
                      {activeCar && (
                        <button
                          type="button"
                          disabled={hostBusy}
                          onClick={() =>
                            onSetRibbonConfirm({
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
                  onChange={(e) => onSelectTrack(e.target.value)}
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
                  onChange={onUploadTrackFile}
                  className="block w-64 cursor-pointer rounded border border-slate-600 bg-slate-900 px-2 py-1 text-xs text-slate-200 file:mr-2 file:rounded file:border-0 file:bg-sky-700 file:px-2 file:py-0.5 file:text-xs file:font-bold file:text-white hover:file:bg-sky-600"
                />
              </label>

              <button
                type="button"
                disabled={hostBusy}
                onClick={onRefreshTracks}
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
                  onChange={onSelectSaveFile}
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
                  Arquivos de Pista inválidos ignorados em tracks/ ({hostTracks.invalidTracks.length}
                  ):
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
            <RoomSettingsForm
              settings={draftSettings}
              disabled={hostBusy}
              onChange={onDraftSettingsChange}
              onSubmit={onApplySettings}
            />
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
                onChange={(e) => onSelectNetwork(e.target.value)}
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
                onClick={onRefreshNetwork}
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
                onClick={onDirectShutdown}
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
              onClick={onDismissIntegrityWarning}
              className="rounded px-1.5 py-0.5 text-[10px] font-bold text-amber-200 hover:bg-amber-900"
            >
              ✕
            </button>
          </div>
        )}
        {autosaveStatus?.storageDegraded && autosaveStatus.storageWarning && (
          <p className="text-xs font-semibold text-amber-300">⚠️ {autosaveStatus.storageWarning}</p>
        )}
        {hostFeedback && <p className="text-xs font-semibold text-emerald-300">{hostFeedback}</p>}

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
  );
}

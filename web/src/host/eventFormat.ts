import type { GameEvent, RoomSnapshot } from '../shared/protocol';
import {
  formatAbandonReason,
  formatDirectionShort,
  formatGear,
  formatRepairTrackName,
  formatTireName,
  formatWeatherName,
  formatWearValue,
} from '../shared/raceMeta';

export function formatEventSummary(ev: GameEvent, room?: RoomSnapshot | null): string {
  const pilotName = (id: string) => room?.pilots.find((p) => p.id === id)?.name ?? id;

  switch (ev.type) {
    case 'pilot_joined':
      return `${ev.name} entrou na Sala`;
    case 'pilot_updated':
      return `${ev.name} atualizou seu perfil`;
    case 'pilot_left':
      return `${pilotName(ev.pilotId)} desvinculou o aparelho`;
    case 'pilot_removed':
      return `${pilotName(ev.pilotId)} removido pelo Anfitrião`;
    case 'settings_updated':
      return `Configurações atualizadas (${ev.settings.totalLaps} voltas)`;
    case 'track_selected':
      return `Pista selecionada: ${ev.trackName}`;
    case 'race_started':
      return `Corrida iniciada (${ev.gridOrder.length} carros · ${ev.sunCount * 10}% Sol / ${ev.rainCount * 10}% Chuva)`;
    case 'tire_chosen':
      return `${pilotName(ev.pilotId)} escolheu pneu ${ev.tireType === 'slick' ? 'Slick' : 'Biscoito'}`;
    case 'weather_routine':
      return ev.triggeredWeatherPoint
        ? `Rotina Meteorológica (Ponto #${ev.triggeredWeatherPoint}): ${formatWeatherName(ev.weather)} · Próx. Ponto #${ev.activeWeatherPoint} (Volta ${ev.triggerLap})`
        : `Rotina Meteorológica: ${formatWeatherName(ev.weather)} · Ponto #${ev.activeWeatherPoint}`;
    case 'pit_action': {
      const name = pilotName(ev.pilotId);
      if (ev.pitAction === 'entered_pit_stop') {
        return `${name} parou em PM nos Boxes (Pit-Stop iniciado)`;
      }
      if (ev.pitAction === 'pit_repair' && ev.repairTrack) {
        const trk = formatRepairTrackName(ev.repairTrack);
        const after = ev.wearAfter !== undefined ? formatWearValue(ev.repairTrack, ev.wearAfter) : '0';
        const kindStr = ev.repairKind === 'slow' ? 'Reparo Lento' : 'Reparo Rápido';
        const tireStr = ev.tireType ? ` · ${formatTireName(ev.tireType)}` : '';
        return `${name} — Pit-Stop: ${kindStr} em ${trk} (→ ${after})${tireStr}`;
      }
      if (ev.pitAction === 'pit_change_tire' && ev.tireType) {
        return `${name} — Pit-Stop: trocou pneus para ${formatTireName(ev.tireType)}`;
      }
      if (ev.pitAction === 'pit_request_release') {
        const diceStr = ev.dice && ev.dice.length === 2 ? ` (${ev.dice[0]}+${ev.dice[1]})` : '';
        if (ev.released) {
          return `${name} — Sinal do mecânico OK${diceStr}: saiu dos Boxes em 1ª`;
        }
        if (ev.reason === 'pit_blocked') {
          return `${name} — Sinal do mecânico OK${diceStr}, mas saídas bloqueadas (permanece em PM)`;
        }
        return `${name} — Sinal do mecânico: dobradinha${diceStr}, permanece em PM`;
      }
      return `${name} executou ação de Pit-Stop`;
    }
    case 'launch_rolled':
      return `${pilotName(ev.pilotId)} rolou 2d6 (${ev.dice[0]}+${ev.dice[1]}=${ev.sum}) — ${ev.launched ? 'largou em 1ª' : 'ficou em PM'}`;
    case 'car_moved':
      return `${pilotName(ev.pilotId)} moveu em ${formatGear(ev.gear)}${ev.useBrake ? '+F' : ''} (${ev.steps} Casa${ev.steps === 1 ? '' : 's'})`;
    case 'lap_completed':
      return ev.finishedRace
        ? `${pilotName(ev.pilotId)} cruzou a Linha de Chegada!`
        : `${pilotName(ev.pilotId)} completou a volta ${ev.lap}/${ev.totalLaps}`;
    case 'collision':
      return `Colisão (${ev.highSpeed ? 'Alta' : 'Baixa'}): ${pilotName(ev.pilotId)} atingiu ${pilotName(ev.targetPilotId)}${ev.triggeredRestart ? ' (Nova Largada)' : ''}`;
    case 'gravel_trap':
      return `${pilotName(ev.pilotId)} atolou na Brita (${ev.highSpeed ? 'Alta' : 'Baixa'})`;
    case 'oil_spin':
      return `${pilotName(ev.pilotId)} sofreu Derrapagem na Mancha de Óleo`;
    case 'oil_straightened':
      return `${pilotName(ev.pilotId)} endireitou o carro após Derrapagem (${formatDirectionShort(ev.direction)})`;
    case 'gravel_returned':
      return `${pilotName(ev.pilotId)} retornou da Brita em 1ª (${formatDirectionShort(ev.direction)})`;
    case 'stayed_stopped':
      return `${pilotName(ev.pilotId)} permaneceu em Ponto Morto (${ev.reason})`;
    case 'restart_triggered':
      return ev.causadorAbandoned
        ? `Nova Largada #${ev.restartCount}! ${pilotName(ev.pilotId)} em Abandono (sem Carro Reserva)`
        : `Nova Largada #${ev.restartCount}! Colisão de ${pilotName(ev.pilotId)} (Carro Reserva consumido)`;
    case 'car_abandoned':
      return `${pilotName(ev.pilotId)} sofreu Abandono (${formatAbandonReason(ev.reason)})`;
    case 'race_finished':
      return ev.reason === 'host_early_finish'
        ? 'Corrida encerrada antecipadamente pelo Anfitrião'
        : 'Bandeirada Final — Corrida encerrada';
    case 'race_paused':
      return 'Corrida Pausada pelo Anfitrião';
    case 'race_resumed':
      return 'Corrida retomada pelo Anfitrião';
    case 'undo_applied':
      return ev.reason
        ? `Desfazer acionado: ${ev.reason}`
        : `Desfazer acionado (restam ${ev.undoDepth} passo(s))`;
    case 'pilot_transfer_created':
      return `Link de transferência gerado para ${pilotName(ev.pilotId)}`;
    case 'pilot_transferred':
      return `${pilotName(ev.pilotId)} assumiu o carro em novo aparelho`;
    case 'pilot_abandoned':
      return `${pilotName(ev.pilotId)} em Abandono (${ev.reason === 'manual' ? 'declarado pelo Anfitrião' : ev.reason})`;
    case 'race_canceled':
      return 'Corrida cancelada — retorno ao Lobby';
    case 'new_race_ready':
      return 'Nova Corrida (mesmo grupo) pronta no Lobby';
    case 'room_reset':
      return 'Sala resetada pelo Anfitrião';
    case 'save_loaded':
      return ev.phase === 'finished'
        ? `Arquivo de Partida encerrado carregado (${ev.trackName})`
        : `Arquivo de Partida carregado (${ev.trackName}) — Retomada de Assentos`;
    case 'seat_claimed':
      return `${pilotName(ev.pilotId)} reivindicou o assento`;
    case 'seat_released':
      return `Assento de ${pilotName(ev.pilotId)} desvinculado pelo Anfitrião`;
  }
}

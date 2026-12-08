import type { GameEvent, RoomSnapshot } from '../shared/protocol';
import { formatAbandonReason, formatDirectionShort, formatGear, formatWeatherName } from '../shared/raceMeta';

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
      return `Rotina Meteorológica: ${formatWeatherName(ev.weather)} · Ponto #${ev.activeWeatherPoint}`;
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
  }
}

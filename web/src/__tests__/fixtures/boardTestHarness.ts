import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { render } from '@testing-library/react';
import { createElement } from 'react';
import { vi } from 'vitest';
import { BoardApp } from '../../board/BoardApp';
import type { AudioCue, AudioCueOptions, BoardAudio, MusicMode } from '../../board/boardAudio';
import { CockpitClient } from '../../shared/client';
import type {
  RaceView,
  RoomSnapshot,
  ServerInfo,
  TrackDefinition,
  WsServerFrame,
} from '../../shared/protocol';

const repoRoot = resolve(__dirname, '..', '..', '..', '..');
export const interlagosTrack = JSON.parse(
  readFileSync(resolve(repoRoot, 'tracks', 'interlagos.track.json'), 'utf8'),
) as TrackDefinition;

export class MockWS {
  static instances: MockWS[] = [];
  readyState = 0;
  onopen: (() => void) | null = null;
  onmessage: ((ev: { data: string }) => void) | null = null;
  onclose: ((ev: { code: number }) => void) | null = null;
  onerror: (() => void) | null = null;

  constructor(_url: string) {
    MockWS.instances.push(this);
  }

  open() {
    this.readyState = 1;
    this.onopen?.();
  }

  receive(frame: WsServerFrame) {
    this.onmessage?.({ data: JSON.stringify(frame) });
  }

  send(_data: string) {}

  close() {
    this.readyState = 3;
    this.onclose?.({ code: 1000 });
  }
}

export function makeInfo(isLoopback = false): ServerInfo {
  return {
    app: 'cockpit-digital',
    version: '0.1.0',
    protocolVersion: 1,
    lanUrls: ['http://192.168.1.25:8080'],
    playUrl: 'http://192.168.1.25:8080/play',
    activeIp: '192.168.1.25',
    port: 8080,
    offline: false,
    isLoopback,
    uiSlots: { board: 'official', controller: 'official' },
  };
}

export function makeRace(
  phaseOrOverrides: RaceView['phase'] | Partial<RaceView> = 'racing',
  subphase: RaceView['subphase'] = '',
): RaceView {
  const overrides: Partial<RaceView> =
    typeof phaseOrOverrides === 'string'
      ? { phase: phaseOrOverrides, subphase }
      : phaseOrOverrides;

  const phase = overrides.phase ?? 'racing';

  return {
    phase,
    subphase: overrides.subphase ?? '',
    round: 1,
    turnOrder: ['pilot-1', 'pilot-2'],
    activeIndex: 0,
    activePilotId: phase === 'racing' ? 'pilot-1' : '',
    leaderLap: 1,
    restartCount: 0,
    restartWindowOpen: false,
    weather: {
      sunCount: 6,
      rainCount: 6,
      sunPct: 50,
      rainPct: 50,
      currentWeather: 'sun',
      activeWeatherPoint: 1,
      triggerLap: 1,
    },
    cars: [
      {
        pilotId: 'pilot-1',
        name: 'Ayrton',
        color: 'yellow',
        gridPosition: 1,
        position: 1,
        q: 5,
        r: -11,
        direction: 3,
        gear: 2,
        vl: 6,
        limiterGear: null,
        tireMismatch: false,
        status: 'racing',
        tireType: 'slick',
        wear: { suspension: 0, tires: 0, spoiler: 0, brakes: 0 },
        reserveCar: true,
        lap: 1,
        started: true,
        progress: 0.2,
      },
      {
        pilotId: 'pilot-2',
        name: 'Alain',
        color: 'red',
        gridPosition: 2,
        position: 2,
        q: 6,
        r: -9,
        direction: 3,
        gear: 2,
        vl: 6,
        limiterGear: null,
        tireMismatch: false,
        status: 'racing',
        tireType: 'slick',
        wear: { suspension: 0, tires: 0, spoiler: 0, brakes: 0 },
        reserveCar: true,
        lap: 1,
        started: true,
        progress: 0.1,
      },
    ],
    standings: [
      { position: 1, pilotId: 'pilot-1', name: 'Ayrton', color: 'yellow', gridPosition: 1, lap: 1, status: 'racing' },
      { position: 2, pilotId: 'pilot-2', name: 'Alain', color: 'red', gridPosition: 2, lap: 1, status: 'racing' },
    ],
    ...overrides,
  };
}

export function makeRoom(
  phaseOrSeq: RoomSnapshot['phase'] | number = 1,
  raceArg?: RaceView | null,
  seqArg = 1,
): RoomSnapshot {
  const phase = typeof phaseOrSeq === 'string' ? phaseOrSeq : (raceArg?.phase ?? 'racing');
  const race = typeof phaseOrSeq === 'string' ? (raceArg ?? null) : (raceArg ?? makeRace());
  const seq = typeof phaseOrSeq === 'string' ? seqArg : phaseOrSeq;

  return {
    protocolVersion: 1,
    seq,
    phase,
    trackId: 'interlagos-f1',
    trackName: 'Interlagos (Grow F-1)',
    trackHash: 'a'.repeat(64),
    settings: {
      totalLaps: 7,
      weatherDeck: { sun: 6, rain: 6 },
      maxTurnAngleDeg: 60,
      turnOrder: 'fixed',
      finishRule: 'all_finish',
    },
    pilots: [
      { id: 'pilot-1', name: 'Ayrton', color: 'yellow', connected: true, seatClaimed: true },
      { id: 'pilot-2', name: 'Alain', color: 'red', connected: true, seatClaimed: true },
    ],
    race,
  };
}

export interface CueCall {
  cue: AudioCue;
  options?: AudioCueOptions;
}

export type FakeBoardAudio = BoardAudio & {
  modes: MusicMode[];
  musicModes: MusicMode[];
  musicEnabledCalls: boolean[];
  sfxEnabledCalls: boolean[];
  unlockCalls: number;
  disposeCalls: number;
  cues: AudioCue[];
  cueCalls: CueCall[];
};

export function makeFakeAudio(): FakeBoardAudio {
  const musicModes: MusicMode[] = [];
  const musicEnabledCalls: boolean[] = [];
  const sfxEnabledCalls: boolean[] = [];
  const cues: AudioCue[] = [];
  const cueCalls: CueCall[] = [];
  const fake: FakeBoardAudio = {
    modes: musicModes,
    musicModes,
    musicEnabledCalls,
    sfxEnabledCalls,
    cues,
    cueCalls,
    unlockCalls: 0,
    disposeCalls: 0,
    playCue: vi.fn((cue: AudioCue, options?: AudioCueOptions) => {
      cues.push(cue);
      cueCalls.push(options ? { cue, options } : { cue });
    }),
    setMusicMode: vi.fn((mode: MusicMode) => {
      musicModes.push(mode);
    }),
    setMusicEnabled: vi.fn((enabled: boolean) => {
      musicEnabledCalls.push(enabled);
    }),
    setSfxEnabled: vi.fn((enabled: boolean) => {
      sfxEnabledCalls.push(enabled);
    }),
    unlock: vi.fn(() => {
      fake.unlockCalls += 1;
    }),
    dispose: vi.fn(() => {
      fake.disposeCalls += 1;
    }),
  };
  return fake;
}

export interface RenderBoardOptions {
  initialRoom?: RoomSnapshot;
  isLoopback?: boolean;
  wsUrl?: string;
  client?: CockpitClient;
  audio?: FakeBoardAudio;
}

export function renderBoardWithFakeAudio(options: RenderBoardOptions = {}) {
  const initialRoom = options.initialRoom ?? makeRoom(1);
  const isLoopback = options.isLoopback ?? false;
  const wsUrl = options.wsUrl ?? (isLoopback ? 'ws://localhost:8080/ws/v1' : 'ws://192.168.1.25:8080/ws/v1');

  const fetchImpl = vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input);
    if (url.endsWith('/api/v1/info')) {
      return new Response(JSON.stringify(makeInfo(isLoopback)), { status: 200 });
    }
    if (url.endsWith('/api/v1/track')) {
      return new Response(
        JSON.stringify({ trackHash: 'a'.repeat(64), track: interlagosTrack }),
        { status: 200 },
      );
    }
    return new Response(JSON.stringify(initialRoom), { status: 200 });
  });

  const client = options.client ?? new CockpitClient({ fetchImpl: fetchImpl as unknown as typeof fetch });
  const fakeAudio = options.audio ?? makeFakeAudio();
  const rendered = render(
    createElement(BoardApp, {
      client,
      wsUrl,
      webSocketFactory: (u: string) => new MockWS(u) as unknown as WebSocket,
      audio: fakeAudio,
    }),
  );

  return { ...rendered, client, fakeAudio };
}

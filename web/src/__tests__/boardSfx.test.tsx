import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { BoardApp } from '../board/BoardApp';
import type { AudioCue, AudioCueOptions, BoardAudio, MusicMode } from '../board/boardAudio';
import { CockpitClient } from '../shared/client';
import type {
  RaceView,
  RoomSnapshot,
  ServerInfo,
  TrackDefinition,
  WsServerFrame,
} from '../shared/protocol';

const repoRoot = resolve(__dirname, '..', '..', '..');
const interlagosTrack = JSON.parse(
  readFileSync(resolve(repoRoot, 'tracks', 'interlagos.track.json'), 'utf8'),
) as TrackDefinition;

class MockWS {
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

function makeInfo(): ServerInfo {
  return {
    app: 'cockpit-digital',
    version: '0.1.0',
    protocolVersion: 1,
    lanUrls: ['http://192.168.1.25:8080'],
    playUrl: 'http://192.168.1.25:8080/play',
    activeIp: '192.168.1.25',
    port: 8080,
    offline: false,
    isLoopback: false,
    uiSlots: { board: 'official', controller: 'official' },
  };
}

function makeRace(): RaceView {
  return {
    phase: 'racing',
    subphase: '',
    round: 1,
    turnOrder: ['pilot-1', 'pilot-2'],
    activeIndex: 0,
    activePilotId: 'pilot-1',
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
  };
}

function makeRoom(seq = 1): RoomSnapshot {
  return {
    protocolVersion: 1,
    seq,
    phase: 'racing',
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
    race: makeRace(),
  };
}

interface CueCall {
  cue: AudioCue;
  options?: AudioCueOptions;
}

function makeFakeAudio(): BoardAudio & {
  cueCalls: CueCall[];
  sfxEnabledCalls: boolean[];
  musicModes: MusicMode[];
} {
  const cueCalls: CueCall[] = [];
  const sfxEnabledCalls: boolean[] = [];
  const musicModes: MusicMode[] = [];
  return {
    cueCalls,
    sfxEnabledCalls,
    musicModes,
    playCue: vi.fn((cue: AudioCue, options?: AudioCueOptions) => {
      cueCalls.push(options ? { cue, options } : { cue });
    }),
    setMusicMode: vi.fn((mode: MusicMode) => {
      musicModes.push(mode);
    }),
    setMusicEnabled: vi.fn((_enabled: boolean) => {}),
    setSfxEnabled: vi.fn((enabled: boolean) => {
      sfxEnabledCalls.push(enabled);
    }),
    unlock: vi.fn(),
    dispose: vi.fn(),
  };
}

function renderBoardWithFakeAudio() {
  const fetchImpl = vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input);
    if (url.endsWith('/api/v1/info')) {
      return new Response(JSON.stringify(makeInfo()), { status: 200 });
    }
    if (url.endsWith('/api/v1/track')) {
      return new Response(
        JSON.stringify({ trackHash: 'a'.repeat(64), track: interlagosTrack }),
        { status: 200 },
      );
    }
    return new Response(JSON.stringify(makeRoom(1)), { status: 200 });
  });

  const client = new CockpitClient({ fetchImpl: fetchImpl as unknown as typeof fetch });
  const fakeAudio = makeFakeAudio();
  const rendered = render(
    <BoardApp
      client={client}
      wsUrl="ws://192.168.1.25:8080/ws/v1"
      webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
      audio={fakeAudio}
    />,
  );

  return { ...rendered, fakeAudio };
}

describe('BoardApp — efeitos sonoros de movimento e acidentes (#52)', () => {
  beforeEach(() => {
    MockWS.instances = [];
    window.localStorage.clear();
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it('plays engine cue scaled by gear on car_moved and appends brake cue when useBrake is true', async () => {
    const { fakeAudio, unmount } = renderBoardWithFakeAudio();
    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[0];
    act(() => {
      ws.open();
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: makeRoom(2),
        events: [
          {
            type: 'car_moved',
            pilotId: 'pilot-1',
            gear: 1,
            useBrake: false,
            direction: 3,
            steps: 1,
            from: { q: 5, r: -11 },
            to: { q: 5, r: -10 },
            path: [{ q: 5, r: -10 }],
            outcome: 'track',
          },
        ],
      });
      ws.receive({
        type: 'state_update',
        seq: 3,
        room: makeRoom(3),
        events: [
          {
            type: 'car_moved',
            pilotId: 'pilot-2',
            gear: 5,
            useBrake: true,
            direction: 3,
            steps: 4,
            from: { q: 6, r: -9 },
            to: { q: 6, r: -5 },
            path: [{ q: 6, r: -8 }, { q: 6, r: -7 }, { q: 6, r: -6 }, { q: 6, r: -5 }],
            outcome: 'track',
          },
        ],
      });
    });

    expect(fakeAudio.cueCalls).toHaveLength(3);
    expect(fakeAudio.cueCalls[0].cue).toBe('engine');
    expect(fakeAudio.cueCalls[0].options?.intensity).toBeCloseTo(1 / 6);

    expect(fakeAudio.cueCalls[1].cue).toBe('engine');
    expect(fakeAudio.cueCalls[1].options?.intensity).toBeCloseTo(5 / 6);
    expect(fakeAudio.cueCalls[1].options?.intensity).toBeGreaterThan(
      fakeAudio.cueCalls[0].options!.intensity!,
    );

    expect(fakeAudio.cueCalls[2]).toEqual({ cue: 'brake' });

    unmount();
  });

  it('plays collision variants, gravel, oil_spin, and lap_complete in event order', async () => {
    const { fakeAudio, unmount } = renderBoardWithFakeAudio();
    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[0];

    act(() => {
      ws.open();
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: makeRoom(2),
        events: [
          {
            type: 'collision',
            pilotId: 'pilot-1',
            targetPilotId: 'pilot-2',
            highSpeed: false,
            triggeredRestart: false,
          },
          {
            type: 'collision',
            pilotId: 'pilot-2',
            targetPilotId: 'pilot-1',
            highSpeed: true,
            triggeredRestart: false,
          },
          {
            type: 'gravel_trap',
            pilotId: 'pilot-1',
            highSpeed: true,
            gravelExitHex: { q: 5, r: -10 },
            gravelDir: 3,
          },
          {
            type: 'oil_spin',
            pilotId: 'pilot-2',
            to: { q: 6, r: -8 },
          },
          {
            type: 'lap_completed',
            pilotId: 'pilot-1',
            lap: 2,
            totalLaps: 7,
            tiresWearDelta: 0,
            finishedRace: false,
          },
        ],
      });
    });

    expect(fakeAudio.cueCalls).toEqual([
      { cue: 'collision', options: { variant: 'low' } },
      { cue: 'collision', options: { variant: 'high' } },
      { cue: 'gravel' },
      { cue: 'oil_spin' },
      { cue: 'lap_complete' },
    ]);

    unmount();
  });

  it('produces zero cues for snapshot, resync, undo_applied/save_loaded, and no-effect events', async () => {
    const { fakeAudio, unmount } = renderBoardWithFakeAudio();
    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[0];

    act(() => {
      ws.open();
      ws.receive({
        type: 'snapshot',
        room: makeRoom(2),
      });
      ws.receive({
        type: 'resync',
        currentSeq: 3,
        oldestSeq: 1,
        truncated: false,
        transitions: [],
        room: makeRoom(3),
      });
      ws.receive({
        type: 'state_update',
        seq: 4,
        room: makeRoom(4),
        events: [
          {
            type: 'car_moved',
            pilotId: 'pilot-1',
            gear: 4,
            direction: 3,
            steps: 4,
            from: { q: 5, r: -11 },
            to: { q: 5, r: -7 },
            path: [{ q: 5, r: -10 }, { q: 5, r: -9 }, { q: 5, r: -8 }, { q: 5, r: -7 }],
            outcome: 'track',
          },
          {
            type: 'undo_applied',
            revertedSeq: 3,
            undoDepth: 0,
            revertedEventsCount: 1,
          },
        ],
      });
      ws.receive({
        type: 'state_update',
        seq: 5,
        room: makeRoom(5),
        events: [
          {
            type: 'save_loaded',
            phase: 'seat_claim',
            trackId: 'interlagos-f1',
            trackName: 'Interlagos (Grow F-1)',
          },
          {
            type: 'lap_completed',
            pilotId: 'pilot-1',
            lap: 1,
            totalLaps: 7,
            tiresWearDelta: 0,
            finishedRace: false,
          },
        ],
      });
      ws.receive({
        type: 'state_update',
        seq: 6,
        room: makeRoom(6),
        events: [
          { type: 'race_paused' },
          { type: 'race_resumed', phase: 'racing' },
          { type: 'pilot_joined', pilotId: 'pilot-3', name: 'Nelson', color: 'blue' },
          { type: 'pilot_updated', pilotId: 'pilot-3', name: 'Nelsinho', color: 'blue' },
          { type: 'pilot_left', pilotId: 'pilot-3' },
          { type: 'pilot_removed', pilotId: 'pilot-3' },
          {
            type: 'settings_updated',
            settings: makeRoom(6).settings,
          },
          {
            type: 'track_selected',
            trackId: 'interlagos-f1',
            trackName: 'Interlagos',
            trackHash: 'b'.repeat(64),
          },
          { type: 'tire_chosen', pilotId: 'pilot-1', tireType: 'rain' },
          { type: 'seat_claimed', pilotId: 'pilot-1' },
          { type: 'seat_released', pilotId: 'pilot-1' },
          { type: 'oil_straightened', pilotId: 'pilot-1', direction: 2, to: { q: 5, r: -7 } },
          { type: 'stayed_stopped', pilotId: 'pilot-2', to: { q: 6, r: -9 }, reason: 'pit' },
          { type: 'race_canceled' },
          { type: 'new_race_ready' },
          { type: 'room_reset' },
        ],
      });
    });

    expect(fakeAudio.cueCalls).toHaveLength(0);
    unmount();
  });

  it('suppresses playCue calls while 🔊 SFX toggle is off and restores them when toggled back on', async () => {
    const { fakeAudio, unmount } = renderBoardWithFakeAudio();
    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[0];

    const sfxBtn = await screen.findByRole('button', { name: 'Efeitos sonoros' });
    expect(sfxBtn).toHaveAttribute('aria-pressed', 'true');

    // Toggle off
    fireEvent.click(sfxBtn);
    expect(sfxBtn).toHaveAttribute('aria-pressed', 'false');
    expect(fakeAudio.sfxEnabledCalls.at(-1)).toBe(false);

    act(() => {
      ws.open();
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: makeRoom(2),
        events: [
          {
            type: 'gravel_trap',
            pilotId: 'pilot-1',
            highSpeed: false,
            gravelExitHex: { q: 5, r: -10 },
            gravelDir: 3,
          },
        ],
      });
    });

    expect(fakeAudio.cueCalls).toHaveLength(0);

    // Toggle back on
    fireEvent.click(sfxBtn);
    expect(sfxBtn).toHaveAttribute('aria-pressed', 'true');
    expect(fakeAudio.sfxEnabledCalls.at(-1)).toBe(true);

    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 3,
        room: makeRoom(3),
        events: [
          {
            type: 'oil_spin',
            pilotId: 'pilot-1',
            to: { q: 5, r: -10 },
          },
        ],
      });
    });

    expect(fakeAudio.cueCalls).toEqual([{ cue: 'oil_spin' }]);
    unmount();
  });
});

describe('BoardApp — efeitos sonoros do fluxo da corrida (#53)', () => {
  beforeEach(() => {
    MockWS.instances = [];
    window.localStorage.clear();
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it('plays launch_dice followed by launch_go or launch_stall on launch_rolled', async () => {
    const { fakeAudio, unmount } = renderBoardWithFakeAudio();
    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[0];

    act(() => {
      ws.open();
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: makeRoom(2),
        events: [
          {
            type: 'launch_rolled',
            pilotId: 'pilot-1',
            dice: [4, 5],
            sum: 9,
            launched: true,
            gear: 1,
            from: { q: 5, r: -11 },
            to: { q: 5, r: -10 },
          },
          {
            type: 'launch_rolled',
            pilotId: 'pilot-2',
            dice: [1, 2],
            sum: 3,
            launched: false,
            gear: 0,
            from: { q: 6, r: -9 },
            to: { q: 6, r: -9 },
          },
        ],
      });
    });

    expect(fakeAudio.cueCalls).toEqual([
      { cue: 'launch_dice' },
      { cue: 'launch_go' },
      { cue: 'launch_dice' },
      { cue: 'launch_stall' },
    ]);

    unmount();
  });

  it('plays race_finish and transitions music mode to finished on race_finished', async () => {
    const { fakeAudio, unmount } = renderBoardWithFakeAudio();
    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[0];

    const finishedRoom = {
      ...makeRoom(2),
      phase: 'finished' as const,
      race: { ...makeRace(), phase: 'finished' as const },
    };

    act(() => {
      ws.open();
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: finishedRoom,
        events: [
          {
            type: 'race_finished',
            standings: finishedRoom.race.standings,
            reason: 'all_finished',
          },
        ],
      });
    });

    expect(fakeAudio.cueCalls).toEqual([{ cue: 'race_finish' }]);
    await waitFor(() => expect(fakeAudio.musicModes.at(-1)).toBe('finished'));

    unmount();
  });

  it('plays rain on weather_routine rain and produces zero cues on weather_routine sun', async () => {
    const { fakeAudio, unmount } = renderBoardWithFakeAudio();
    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[0];

    act(() => {
      ws.open();
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: makeRoom(2),
        events: [
          {
            type: 'weather_routine',
            weather: 'sun',
            activeWeatherPoint: 2,
            triggerLap: 2,
            sunCount: 5,
            rainCount: 6,
          },
        ],
      });
    });

    expect(fakeAudio.cueCalls).toHaveLength(0);

    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 3,
        room: makeRoom(3),
        events: [
          {
            type: 'weather_routine',
            weather: 'rain',
            activeWeatherPoint: 3,
            triggerLap: 3,
            sunCount: 5,
            rainCount: 5,
          },
        ],
      });
    });

    expect(fakeAudio.cueCalls).toEqual([{ cue: 'rain' }]);
    unmount();
  });

  it('plays pit_stop on pit_action and abandon on car_abandoned and pilot_abandoned', async () => {
    const { fakeAudio, unmount } = renderBoardWithFakeAudio();
    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[0];

    act(() => {
      ws.open();
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: makeRoom(2),
        events: [
          {
            type: 'pit_action',
            pilotId: 'pilot-1',
            pitAction: 'entered_pit_stop',
          },
          {
            type: 'car_abandoned',
            pilotId: 'pilot-1',
            reason: 'tires',
            abandonOrder: 1,
          },
          {
            type: 'pilot_abandoned',
            pilotId: 'pilot-2',
            reason: 'manual',
          },
        ],
      });
    });

    expect(fakeAudio.cueCalls).toEqual([
      { cue: 'pit_stop' },
      { cue: 'abandon' },
      { cue: 'abandon' },
    ]);

    unmount();
  });

  it('suppresses race-flow SFX on undo_applied, save_loaded, and snapshot/resync', async () => {
    const { fakeAudio, unmount } = renderBoardWithFakeAudio();
    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[0];

    act(() => {
      ws.open();
      ws.receive({
        type: 'snapshot',
        room: { ...makeRoom(2), phase: 'finished' },
      });
      ws.receive({
        type: 'state_update',
        seq: 3,
        room: makeRoom(3),
        events: [
          {
            type: 'undo_applied',
            revertedSeq: 2,
            undoDepth: 0,
            revertedEventsCount: 1,
          },
          {
            type: 'launch_rolled',
            pilotId: 'pilot-1',
            dice: [4, 5],
            sum: 9,
            launched: true,
            gear: 1,
            from: { q: 5, r: -11 },
            to: { q: 5, r: -10 },
          },
          {
            type: 'pit_action',
            pilotId: 'pilot-1',
            pitAction: 'pit_repair',
          },
          {
            type: 'weather_routine',
            weather: 'rain',
            activeWeatherPoint: 2,
            triggerLap: 2,
            sunCount: 5,
            rainCount: 5,
          },
          {
            type: 'car_abandoned',
            pilotId: 'pilot-1',
            reason: 'suspension',
            abandonOrder: 1,
          },
          {
            type: 'race_finished',
            standings: makeRace().standings,
            reason: 'all_finished',
          },
        ],
      });
    });

    expect(fakeAudio.cueCalls).toHaveLength(0);
    unmount();
  });
});

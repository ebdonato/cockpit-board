import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { BoardApp } from '../board/BoardApp';
import { createWebBoardAudio, type AudioCue, type BoardAudio, type MusicMode } from '../board/boardAudio';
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

function makeInfo(isLoopback: boolean): ServerInfo {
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

function makeRace(
  phase: RaceView['phase'] = 'racing',
  subphase: RaceView['subphase'] = '',
): RaceView {
  return {
    phase,
    subphase,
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
  };
}

function makeRoom(phase: RoomSnapshot['phase'], race: RaceView | null, seq = 1): RoomSnapshot {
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

function makeFakeAudio(): BoardAudio & {
  modes: MusicMode[];
  musicEnabledCalls: boolean[];
  sfxEnabledCalls: boolean[];
  unlockCalls: number;
  disposeCalls: number;
  cues: AudioCue[];
} {
  const modes: MusicMode[] = [];
  const musicEnabledCalls: boolean[] = [];
  const sfxEnabledCalls: boolean[] = [];
  const cues: AudioCue[] = [];
  const fake = {
    modes,
    musicEnabledCalls,
    sfxEnabledCalls,
    cues,
    unlockCalls: 0,
    disposeCalls: 0,
    playCue: vi.fn((cue: AudioCue) => {
      cues.push(cue);
    }),
    setMusicMode: vi.fn((mode: MusicMode) => {
      modes.push(mode);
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

function createFakeAudioContext() {
  const createdSources: Array<{
    buffer: AudioBuffer | null;
    loop: boolean;
    playbackRate: { value: number };
    started: boolean;
    stopped: boolean;
    connectedTo: unknown[];
    connect: (dest: unknown) => void;
    start: (when?: number) => void;
    stop: (when?: number) => void;
    disconnect: () => void;
  }> = [];

  const createdGains: Array<{
    gain: { value: number };
    connectedTo: unknown[];
    connect: (dest: unknown) => void;
    disconnect: () => void;
  }> = [];

  const ctx = {
    state: 'suspended' as AudioContextState,
    currentTime: 0,
    destination: { kind: 'destination' },
    resume: vi.fn(async () => {
      ctx.state = 'running';
    }),
    close: vi.fn(async () => {
      ctx.state = 'closed';
    }),
    decodeAudioData: vi.fn(async (_buf: ArrayBuffer) => ({ duration: 12 }) as AudioBuffer),
    createGain: vi.fn(() => {
      const node = {
        gain: { value: 1 },
        connectedTo: [] as unknown[],
        connect(dest: unknown) {
          node.connectedTo.push(dest);
        },
        disconnect: vi.fn(),
      };
      createdGains.push(node);
      return node as unknown as GainNode;
    }),
    createBufferSource: vi.fn(() => {
      const src = {
        buffer: null as AudioBuffer | null,
        loop: false,
        playbackRate: { value: 1 },
        started: false,
        stopped: false,
        connectedTo: [] as unknown[],
        connect(dest: unknown) {
          src.connectedTo.push(dest);
        },
        start() {
          src.started = true;
        },
        stop() {
          src.stopped = true;
        },
        disconnect: vi.fn(),
      };
      createdSources.push(src);
      return src as unknown as AudioBufferSourceNode;
    }),
  };

  return { ctx: ctx as unknown as AudioContext, createdSources, createdGains };
}

describe('boardAudio — módulo Web Audio do Tabuleiro', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it('does not create AudioContext before unlock() and discards playCue() calls before unlock()', async () => {
    const { ctx, createdSources } = createFakeAudioContext();
    const AudioCtxCtor = vi.fn(() => ctx);
    vi.stubGlobal('AudioContext', AudioCtxCtor);

    const fetchImpl = vi.fn(async () => new Response(new Uint8Array([1, 2, 3, 4]), { status: 200 }));
    const audio = createWebBoardAudio({
      fetchImpl: fetchImpl as unknown as typeof fetch,
      sfxPaths: { collision: '/audio/collision.mp3' },
    });

    // Allow preload fetch promises to settle
    await Promise.resolve();
    await Promise.resolve();

    expect(AudioCtxCtor).not.toHaveBeenCalled();

    // Calls before unlock() must be discarded silently (never queued)
    audio.playCue('collision' satisfies AudioCue);
    expect(AudioCtxCtor).not.toHaveBeenCalled();
    expect(createdSources).toHaveLength(0);

    // Unlock creates/resumes AudioContext and does NOT replay previously discarded cues
    audio.unlock();
    await vi.waitFor(() => expect(ctx.decodeAudioData).toHaveBeenCalled());
    expect(AudioCtxCtor).toHaveBeenCalledTimes(1);
    expect(createdSources).toHaveLength(0);

    // Subsequent cue plays after unlock()
    audio.playCue('collision');
    expect(createdSources.some((s) => !s.loop && s.started)).toBe(true);

    audio.dispose?.();
  });

  it('handles missing AudioContext, fetch 404, network errors, and decode errors silently', async () => {
    vi.stubGlobal('AudioContext', undefined);
    vi.stubGlobal('webkitAudioContext', undefined);

    const failingFetch = vi.fn(async () => new Response(null, { status: 404 }));
    const audioNoCtx = createWebBoardAudio({
      fetchImpl: failingFetch as unknown as typeof fetch,
    });
    expect(() => {
      audioNoCtx.unlock();
      audioNoCtx.setMusicMode('race');
      audioNoCtx.playCue('engine');
      audioNoCtx.dispose?.();
    }).not.toThrow();

    // Now with AudioContext present, but fetch rejects & decode rejects
    const { ctx } = createFakeAudioContext();
    (ctx.decodeAudioData as ReturnType<typeof vi.fn>).mockRejectedValue(new Error('bad mp3'));
    vi.stubGlobal('AudioContext', vi.fn(() => ctx));

    const rejectingFetch = vi.fn(async (input: RequestInfo | URL) => {
      if (String(input).includes('music.mp3')) {
        return new Response(new Uint8Array([9, 9]), { status: 200 });
      }
      throw new Error('network down');
    });

    const audioErr = createWebBoardAudio({
      fetchImpl: rejectingFetch as unknown as typeof fetch,
      sfxPaths: { brake: '/audio/brake.mp3' },
    });
    audioErr.unlock();
    audioErr.setMusicMode('race');
    audioErr.playCue('brake');
    await new Promise((r) => setTimeout(r, 10));
    audioErr.dispose?.();
  });

  it('loops background music with gain quieter than SFX and stops on off/finished or mute', async () => {
    const { ctx, createdSources, createdGains } = createFakeAudioContext();
    vi.stubGlobal('AudioContext', vi.fn(() => ctx));

    const fetchImpl = vi.fn(async () => new Response(new Uint8Array([1, 2, 3, 4]), { status: 200 }));
    const audio = createWebBoardAudio({
      fetchImpl: fetchImpl as unknown as typeof fetch,
      sfxPaths: { collision: '/audio/collision.mp3' },
    });

    audio.setMusicMode('lobby');
    audio.unlock();

    await vi.waitFor(() => expect(createdSources.length).toBe(1));
    const musicGain = createdGains[0];
    const sfxGain = createdGains[1];
    expect(createdSources[0].loop).toBe(true);
    expect(createdSources[0].started).toBe(true);
    expect(musicGain.gain.value).toBeCloseTo(0.1);
    expect(sfxGain.gain.value).toBeGreaterThanOrEqual(0.85);
    expect(sfxGain.gain.value).toBeLessThanOrEqual(1);

    audio.setMusicMode('race');
    expect(musicGain.gain.value).toBeCloseTo(0.25);
    expect(musicGain.gain.value).toBeLessThan(sfxGain.gain.value);

    audio.setMusicMode('paused');
    expect(musicGain.gain.value).toBeCloseTo(0.1);

    // Muting music stops the active source; unmuting restarts it
    audio.setMusicEnabled(false);
    expect(createdSources[0].stopped).toBe(true);
    expect(musicGain.gain.value).toBe(0);

    audio.setMusicEnabled(true);
    expect(createdSources.length).toBe(2);
    expect(createdSources[1].loop).toBe(true);
    expect(createdSources[1].started).toBe(true);
    expect(musicGain.gain.value).toBeCloseTo(0.1);

    // Finished stops music
    audio.setMusicMode('finished');
    expect(createdSources[1].stopped).toBe(true);
    expect(musicGain.gain.value).toBe(0);

    // SFX toggle suppresses playCue
    audio.setSfxEnabled(false);
    const countBeforeMutedSfx = createdSources.length;
    audio.playCue('collision');
    expect(createdSources.length).toBe(countBeforeMutedSfx);

    audio.setSfxEnabled(true);
    audio.playCue('collision');
    expect(createdSources.length).toBe(countBeforeMutedSfx + 1);

    audio.dispose?.();
  });

  it('wires default /audio/sfx/* assets, distinguishes collision variants, and modulates engine intensity', async () => {
    const { ctx, createdSources, createdGains } = createFakeAudioContext();
    const urlByTag = new Map<number, string>();
    let tagCounter = 10;
    const fetchImpl = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      const tag = ++tagCounter;
      urlByTag.set(tag, url);
      return new Response(new Uint8Array([tag, 0, 0, 0]), { status: 200 });
    });
    (ctx.decodeAudioData as ReturnType<typeof vi.fn>).mockImplementation(
      async (buf: ArrayBuffer) => {
        const tag = new Uint8Array(buf)[0];
        return { duration: 1, tag, url: urlByTag.get(tag) } as unknown as AudioBuffer;
      },
    );
    vi.stubGlobal('AudioContext', vi.fn(() => ctx));

    const audio = createWebBoardAudio({
      fetchImpl: fetchImpl as unknown as typeof fetch,
    });

    const fetchedUrls = fetchImpl.mock.calls.map(([u]) => String(u));
    expect(fetchedUrls).toContain('/audio/sfx/engine.ogg');
    expect(fetchedUrls).toContain('/audio/sfx/brake.ogg');
    expect(fetchedUrls).toContain('/audio/sfx/collision-low.ogg');
    expect(fetchedUrls).toContain('/audio/sfx/collision-high.ogg');
    expect(fetchedUrls).toContain('/audio/sfx/gravel.ogg');
    expect(fetchedUrls).toContain('/audio/sfx/oil-spin.wav');
    expect(fetchedUrls).toContain('/audio/sfx/lap-complete.ogg');
    expect(fetchedUrls).toContain('/audio/sfx/launch-dice.ogg');
    expect(fetchedUrls).toContain('/audio/sfx/launch-go.ogg');
    expect(fetchedUrls).toContain('/audio/sfx/launch-stall.ogg');
    expect(fetchedUrls).toContain('/audio/sfx/race-finish.ogg');
    expect(fetchedUrls).toContain('/audio/sfx/rain.ogg');
    expect(fetchedUrls).toContain('/audio/sfx/pit-stop.ogg');
    expect(fetchedUrls).toContain('/audio/sfx/abandon.ogg');

    audio.unlock();
    await vi.waitFor(() => expect(ctx.decodeAudioData).toHaveBeenCalledTimes(15));

    audio.playCue('engine', { intensity: 1 / 6 });
    audio.playCue('engine', { intensity: 5 / 6 });
    audio.playCue('brake');
    audio.playCue('collision', { variant: 'low' });
    audio.playCue('collision', { variant: 'high' });
    audio.playCue('gravel');
    audio.playCue('oil_spin');
    audio.playCue('lap_complete');
    audio.playCue('launch_dice');
    audio.playCue('launch_go');
    audio.playCue('launch_stall');
    audio.playCue('race_finish');
    audio.playCue('rain');
    audio.playCue('pit_stop');
    audio.playCue('abandon');

    expect(createdSources).toHaveLength(15);
    const [
      engLow,
      engHigh,
      brakeSrc,
      colLow,
      colHigh,
      gravelSrc,
      oilSrc,
      lapSrc,
      diceSrc,
      goSrc,
      stallSrc,
      finishSrc,
      rainSrc,
      pitSrc,
      abandonSrc,
    ] = createdSources;

    expect((engLow.buffer as unknown as { url: string }).url).toBe('/audio/sfx/engine.ogg');
    expect((engHigh.buffer as unknown as { url: string }).url).toBe('/audio/sfx/engine.ogg');
    expect(engHigh.playbackRate.value).toBeGreaterThan(engLow.playbackRate.value);
    // Gains[0] = musicGain, Gains[1] = sfxGain, Gains[2] = engLow cueGain, Gains[3] = engHigh cueGain
    expect(createdGains[3].gain.value).toBeGreaterThan(createdGains[2].gain.value);

    expect((brakeSrc.buffer as unknown as { url: string }).url).toBe('/audio/sfx/brake.ogg');
    expect((colLow.buffer as unknown as { url: string }).url).toBe('/audio/sfx/collision-low.ogg');
    expect((colHigh.buffer as unknown as { url: string }).url).toBe('/audio/sfx/collision-high.ogg');
    expect((gravelSrc.buffer as unknown as { url: string }).url).toBe('/audio/sfx/gravel.ogg');
    expect((oilSrc.buffer as unknown as { url: string }).url).toBe('/audio/sfx/oil-spin.wav');
    expect((lapSrc.buffer as unknown as { url: string }).url).toBe('/audio/sfx/lap-complete.ogg');
    expect((diceSrc.buffer as unknown as { url: string }).url).toBe('/audio/sfx/launch-dice.ogg');
    expect((goSrc.buffer as unknown as { url: string }).url).toBe('/audio/sfx/launch-go.ogg');
    expect((stallSrc.buffer as unknown as { url: string }).url).toBe('/audio/sfx/launch-stall.ogg');
    expect((finishSrc.buffer as unknown as { url: string }).url).toBe('/audio/sfx/race-finish.ogg');
    expect((rainSrc.buffer as unknown as { url: string }).url).toBe('/audio/sfx/rain.ogg');
    expect((pitSrc.buffer as unknown as { url: string }).url).toBe('/audio/sfx/pit-stop.ogg');
    expect((abandonSrc.buffer as unknown as { url: string }).url).toBe('/audio/sfx/abandon.ogg');

    audio.dispose?.();
  });
});

describe('BoardApp — música por fase, toggles 🎵/🔊, unlock por gesto e resync', () => {
  beforeEach(() => {
    MockWS.instances = [];
    window.localStorage.clear();
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it('maps room phase transitions to MusicMode (including seat_claim and resync) and disposes on unmount', async () => {
    const fetchImpl = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.endsWith('/api/v1/info')) {
        return new Response(JSON.stringify(makeInfo(false)), { status: 200 });
      }
      if (url.endsWith('/api/v1/track')) {
        return new Response(JSON.stringify({ trackHash: 'a'.repeat(64), track: interlagosTrack }), { status: 200 });
      }
      return new Response(JSON.stringify(makeRoom('lobby', null, 1)), { status: 200 });
    });

    const client = new CockpitClient({ fetchImpl: fetchImpl as unknown as typeof fetch });
    const fakeAudio = makeFakeAudio();

    const { unmount } = render(
      <BoardApp
        client={client}
        wsUrl="ws://192.168.1.25:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
        audio={fakeAudio}
      />,
    );

    // Before initial room fetch settles: 'off', then once lobby loads: 'lobby'
    await waitFor(() => expect(fakeAudio.modes).toContain('lobby'));
    expect(fakeAudio.modes[0]).toBe('off');

    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[0];
    act(() => {
      ws.open();
      ws.receive({
        type: 'snapshot',
        room: makeRoom('starting', makeRace('starting', 'tire_selection'), 2),
      });
    });
    await waitFor(() => expect(fakeAudio.modes.at(-1)).toBe('race'));

    // Racing phase stays 'race'
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 3,
        room: makeRoom('racing', makeRace('racing'), 3),
        events: [],
      });
    });
    expect(fakeAudio.modes.at(-1)).toBe('race');

    // Paused -> 'paused'
    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 4,
        room: makeRoom('paused', makeRace('paused'), 4),
        events: [{ type: 'race_paused' }],
      });
    });
    await waitFor(() => expect(fakeAudio.modes.at(-1)).toBe('paused'));

    // seat_claim -> 'lobby'
    act(() => {
      ws.receive({
        type: 'snapshot',
        room: makeRoom('seat_claim', makeRace('paused'), 5),
      });
    });
    await waitFor(() => expect(fakeAudio.modes.at(-1)).toBe('lobby'));

    // resync updates room state & music mode cleanly without triggering cues
    act(() => {
      ws.receive({
        type: 'resync',
        currentSeq: 6,
        oldestSeq: 1,
        truncated: false,
        transitions: [],
        room: makeRoom('finished', makeRace('finished'), 6),
      });
    });
    await waitFor(() => expect(fakeAudio.modes.at(-1)).toBe('finished'));
    expect(fakeAudio.cues).toHaveLength(0);

    unmount();
    expect(fakeAudio.disposeCalls).toBe(1);
  });

  it('calls audio.unlock() once on the first user gesture (pointerdown or keydown)', async () => {
    const fetchImpl = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.endsWith('/api/v1/info')) {
        return new Response(JSON.stringify(makeInfo(false)), { status: 200 });
      }
      if (url.endsWith('/api/v1/track')) {
        return new Response(JSON.stringify({ trackHash: 'a'.repeat(64), track: interlagosTrack }), { status: 200 });
      }
      return new Response(JSON.stringify(makeRoom('lobby', null, 1)), { status: 200 });
    });

    const client = new CockpitClient({ fetchImpl: fetchImpl as unknown as typeof fetch });
    const audio1 = makeFakeAudio();
    const { unmount } = render(
      <BoardApp
        client={client}
        wsUrl="ws://192.168.1.25:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
        audio={audio1}
      />,
    );

    expect(audio1.unlockCalls).toBe(0);
    await screen.findAllByText(/Ayrton · Renoude/i);
    fireEvent.pointerDown(window);
    fireEvent.keyDown(window, { key: 'Enter' });
    expect(audio1.unlockCalls).toBe(1);
    unmount();

    const audio2 = makeFakeAudio();
    const view2 = render(
      <BoardApp
        client={client}
        wsUrl="ws://192.168.1.25:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
        audio={audio2}
      />,
    );
    await screen.findAllByText(/Ayrton · Renoude/i);
    fireEvent.keyDown(window, { key: ' ' });
    fireEvent.pointerDown(window);
    expect(audio2.unlockCalls).toBe(1);
    view2.unmount();
  });

  it('renders 🎵 and 🔊 toggles for both host and LAN viewers, persists to localStorage, and restores on remount', async () => {
    const makeFetch = (isLoopback: boolean) =>
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input);
        if (url.endsWith('/api/v1/info')) {
          return new Response(JSON.stringify(makeInfo(isLoopback)), { status: 200 });
        }
        if (url.endsWith('/api/v1/track')) {
          return new Response(JSON.stringify({ trackHash: 'a'.repeat(64), track: interlagosTrack }), { status: 200 });
        }
        return new Response(JSON.stringify(makeRoom('lobby', null, 1)), { status: 200 });
      });

    // 1. Non-host LAN viewer sees both toggles before host controls (which are absent)
    const lanClient = new CockpitClient({ fetchImpl: makeFetch(false) as unknown as typeof fetch });
    const audio1 = makeFakeAudio();
    const view1 = render(
      <BoardApp
        client={lanClient}
        wsUrl="ws://192.168.1.25:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
        audio={audio1}
      />,
    );

    const musicBtn1 = await screen.findByRole('button', { name: 'Música de fundo' });
    const sfxBtn1 = screen.getByRole('button', { name: 'Efeitos sonoros' });
    expect(musicBtn1).toHaveTextContent('🎵');
    expect(sfxBtn1).toHaveTextContent('🔊');
    expect(musicBtn1).toHaveAttribute('aria-pressed', 'true');
    expect(sfxBtn1).toHaveAttribute('aria-pressed', 'true');
    expect(audio1.musicEnabledCalls.at(-1)).toBe(true);
    expect(audio1.sfxEnabledCalls.at(-1)).toBe(true);

    // Toggle both off
    fireEvent.click(musicBtn1);
    fireEvent.click(sfxBtn1);

    expect(musicBtn1).toHaveAttribute('aria-pressed', 'false');
    expect(sfxBtn1).toHaveAttribute('aria-pressed', 'false');
    expect(audio1.musicEnabledCalls.at(-1)).toBe(false);
    expect(audio1.sfxEnabledCalls.at(-1)).toBe(false);
    expect(window.localStorage.getItem('cockpit.board.musicEnabled')).toBe('false');
    expect(window.localStorage.getItem('cockpit.board.sfxEnabled')).toBe('false');

    view1.unmount();

    // 2. Host localhost remount restores saved false states and places toggles before ⚙️ Anfitrião button
    const hostClient = new CockpitClient({ fetchImpl: makeFetch(true) as unknown as typeof fetch });
    const audio2 = makeFakeAudio();
    const view2 = render(
      <BoardApp
        client={hostClient}
        wsUrl="ws://localhost:8080/ws/v1"
        webSocketFactory={(u) => new MockWS(u) as unknown as WebSocket}
        audio={audio2}
      />,
    );

    const hostBtn = await screen.findByRole('button', { name: /Anfitrião/i });
    const musicBtn2 = screen.getByRole('button', { name: 'Música de fundo' });
    const sfxBtn2 = screen.getByRole('button', { name: 'Efeitos sonoros' });

    expect(musicBtn2).toHaveAttribute('aria-pressed', 'false');
    expect(sfxBtn2).toHaveAttribute('aria-pressed', 'false');
    expect(audio2.musicEnabledCalls.at(-1)).toBe(false);
    expect(audio2.sfxEnabledCalls.at(-1)).toBe(false);

    // Verify 🎵 and 🔊 appear before ⚙️ Anfitrião in DOM order
    expect(musicBtn2.compareDocumentPosition(hostBtn) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(sfxBtn2.compareDocumentPosition(hostBtn) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();

    // Re-enable music
    fireEvent.click(musicBtn2);
    expect(musicBtn2).toHaveAttribute('aria-pressed', 'true');
    expect(audio2.musicEnabledCalls.at(-1)).toBe(true);
    expect(window.localStorage.getItem('cockpit.board.musicEnabled')).toBe('true');

    view2.unmount();
  });
});

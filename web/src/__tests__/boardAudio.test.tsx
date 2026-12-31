import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { createWebBoardAudio, type AudioCue } from '../board/boardAudio';
import {
  MockWS,
  makeFakeAudio,
  makeRace,
  makeRoom,
  renderBoardWithFakeAudio,
} from './fixtures/boardTestHarness';

function createFakeAudioContext(options: { initialState?: string; resumeToState?: string } = {}) {
  const createdSources: Array<{
    buffer: AudioBuffer | null;
    loop: boolean;
    playbackRate: { value: number };
    onended: (() => void) | null;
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

  const listeners = new Map<string, Set<() => void>>();

  const ctx = {
    state: (options.initialState ?? 'suspended') as AudioContextState,
    currentTime: 0,
    destination: { kind: 'destination' },
    addEventListener: vi.fn((type: string, cb: () => void) => {
      if (!listeners.has(type)) listeners.set(type, new Set());
      listeners.get(type)!.add(cb);
    }),
    removeEventListener: vi.fn((type: string, cb: () => void) => {
      listeners.get(type)?.delete(cb);
    }),
    resume: vi.fn(async () => {
      if (options.resumeToState !== undefined) {
        ctx.state = options.resumeToState as AudioContextState;
      } else {
        ctx.state = 'running';
      }
      for (const cb of listeners.get('statechange') ?? []) cb();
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
        onended: null as (() => void) | null,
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

  function setState(nextState: string) {
    ctx.state = nextState as AudioContextState;
    for (const cb of listeners.get('statechange') ?? []) cb();
  }

  return {
    ctx: ctx as unknown as AudioContext,
    rawCtx: ctx,
    createdSources,
    createdGains,
    setState,
  };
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

  it('resumes suspended/interrupted AudioContext on paused -> race, playCue(), and visibilitychange', async () => {
    const { ctx, rawCtx, createdSources, createdGains, setState } = createFakeAudioContext();
    vi.stubGlobal('AudioContext', vi.fn(() => ctx));

    const fetchImpl = vi.fn(async () => new Response(new Uint8Array([1, 2, 3, 4]), { status: 200 }));
    const audio = createWebBoardAudio({
      fetchImpl: fetchImpl as unknown as typeof fetch,
      sfxPaths: { collision: '/audio/collision.mp3' },
    });

    audio.setMusicMode('race');
    audio.unlock();
    await vi.waitFor(() => expect(createdSources.length).toBe(1));
    await vi.waitFor(() => expect(ctx.state).toBe('running'));
    const musicGain = createdGains[0];
    expect(musicGain.gain.value).toBeCloseTo(0.25);

    const resumeCallsBeforePause = rawCtx.resume.mock.calls.length;

    // Simulate OS/browser suspending AudioContext during pause
    audio.setMusicMode('paused');
    setState('suspended');
    expect(audio.isRunning?.()).toBe(false);
    expect(audio.needsUserGesture?.()).toBe(true);

    // Resuming race triggers ctx.resume() and restores gain
    audio.setMusicMode('race');
    await vi.waitFor(() => expect(rawCtx.resume.mock.calls.length).toBe(resumeCallsBeforePause + 1));
    await vi.waitFor(() => expect(ctx.state).toBe('running'));
    expect(musicGain.gain.value).toBeCloseTo(0.25);
    expect(audio.isRunning?.()).toBe(true);

    // Simulate Safari/WebKit 'interrupted' state during pause
    audio.setMusicMode('paused');
    setState('interrupted');
    expect(audio.needsUserGesture?.()).toBe(true);

    audio.setMusicMode('race');
    await vi.waitFor(() => expect(rawCtx.resume.mock.calls.length).toBe(resumeCallsBeforePause + 2));
    await vi.waitFor(() => expect(ctx.state).toBe('running'));
    expect(musicGain.gain.value).toBeCloseTo(0.25);

    // playCue() also tries to resume when context is suspended
    setState('suspended');
    audio.playCue('collision');
    await vi.waitFor(() => expect(rawCtx.resume.mock.calls.length).toBe(resumeCallsBeforePause + 3));
    await vi.waitFor(() => expect(ctx.state).toBe('running'));

    // visibilitychange to visible tries to resume suspended context
    setState('suspended');
    Object.defineProperty(document, 'visibilityState', {
      configurable: true,
      get: () => 'visible',
    });
    document.dispatchEvent(new Event('visibilitychange'));
    await vi.waitFor(() => expect(rawCtx.resume.mock.calls.length).toBe(resumeCallsBeforePause + 4));
    await vi.waitFor(() => expect(ctx.state).toBe('running'));

    audio.dispose?.();
  });

  it('recreates looped musicSource after unexpected onended while ignoring intentional stops', async () => {
    const { ctx, createdSources, createdGains, setState } = createFakeAudioContext();
    vi.stubGlobal('AudioContext', vi.fn(() => ctx));

    const fetchImpl = vi.fn(async () => new Response(new Uint8Array([1, 2, 3, 4]), { status: 200 }));
    const audio = createWebBoardAudio({
      fetchImpl: fetchImpl as unknown as typeof fetch,
      sfxPaths: {},
    });

    audio.setMusicMode('race');
    audio.unlock();
    await vi.waitFor(() => expect(createdSources.length).toBe(1));
    await vi.waitFor(() => expect(ctx.state).toBe('running'));
    const musicGain = createdGains[0];

    // Source ends unexpectedly while context is suspended during pause
    audio.setMusicMode('paused');
    setState('suspended');
    const firstOnEnded = createdSources[0].onended;
    expect(firstOnEnded).toBeTypeOf('function');
    firstOnEnded?.();

    // Still suspended -> should not spawn duplicate yet
    expect(createdSources.length).toBe(1);

    // Returning to race resumes context and recreates looped musicSource
    audio.setMusicMode('race');
    await vi.waitFor(() => expect(createdSources.length).toBe(2));
    expect(createdSources[1].loop).toBe(true);
    expect(createdSources[1].started).toBe(true);
    expect(musicGain.gain.value).toBeCloseTo(0.25);

    // Intentional mute clears onended and does not restart playback
    const secondSource = createdSources[1];
    const savedSecondOnEnded = secondSource.onended;
    audio.setMusicEnabled(false);
    expect(secondSource.stopped).toBe(true);
    expect(secondSource.onended).toBeNull();
    savedSecondOnEnded?.();
    expect(createdSources.length).toBe(2);

    // Re-enable music, then finish -> intentional stop clears onended
    audio.setMusicEnabled(true);
    await vi.waitFor(() => expect(createdSources.length).toBe(3));
    const thirdSource = createdSources[2];
    audio.setMusicMode('finished');
    expect(thirdSource.stopped).toBe(true);
    expect(thirdSource.onended).toBeNull();
    expect(createdSources.length).toBe(3);

    audio.dispose?.();
  });

  it('supports tryAutoUnlock() when autoplay succeeds and stays locked with needsUserGesture() when blocked', async () => {
    // Case 1: browser allows autoplay (context starts running)
    const allowed = createFakeAudioContext({ initialState: 'running' });
    vi.stubGlobal('AudioContext', vi.fn(() => allowed.ctx));

    const fetchImpl = vi.fn(async () => new Response(new Uint8Array([1, 2, 3, 4]), { status: 200 }));
    const audioAllowed = createWebBoardAudio({
      fetchImpl: fetchImpl as unknown as typeof fetch,
      sfxPaths: { collision: '/audio/collision.mp3' },
    });

    audioAllowed.setMusicMode('race');
    audioAllowed.tryAutoUnlock?.();
    await vi.waitFor(() => expect(allowed.createdSources.length).toBe(1));
    expect(audioAllowed.isRunning?.()).toBe(true);
    expect(audioAllowed.needsUserGesture?.()).toBe(false);
    expect(allowed.createdSources[0].loop).toBe(true);
    audioAllowed.dispose?.();

    // Case 2: browser blocks autoplay (resume() stays suspended)
    const blocked = createFakeAudioContext({ initialState: 'suspended', resumeToState: 'suspended' });
    vi.stubGlobal('AudioContext', vi.fn(() => blocked.ctx));

    const listener = vi.fn();
    const audioBlocked = createWebBoardAudio({
      fetchImpl: fetchImpl as unknown as typeof fetch,
      sfxPaths: { collision: '/audio/collision.mp3' },
    });
    const unsub = audioBlocked.subscribe?.(listener);

    audioBlocked.setMusicMode('race');
    audioBlocked.tryAutoUnlock?.();
    await Promise.resolve();
    await Promise.resolve();

    expect(audioBlocked.isRunning?.()).toBe(false);
    expect(audioBlocked.needsUserGesture?.()).toBe(true);
    expect(listener).toHaveBeenCalled();

    // Pre-unlock cues must still be discarded while autoplay is blocked
    audioBlocked.playCue('collision');
    expect(blocked.createdSources).toHaveLength(0);

    // Explicit unlock from user gesture now allows running
    blocked.rawCtx.resume.mockImplementationOnce(async () => {
      blocked.setState('running');
    });
    audioBlocked.unlock();
    await vi.waitFor(() => expect(audioBlocked.isRunning?.()).toBe(true));
    expect(audioBlocked.needsUserGesture?.()).toBe(false);
    await vi.waitFor(() => expect(blocked.createdSources.length).toBe(1));

    unsub?.();
    audioBlocked.dispose?.();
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
    const { fakeAudio, unmount } = renderBoardWithFakeAudio({
      initialRoom: makeRoom('lobby', null, 1),
    });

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
    const audio1 = makeFakeAudio();
    const { client, unmount } = renderBoardWithFakeAudio({
      initialRoom: makeRoom('lobby', null, 1),
      audio: audio1,
    });

    expect(audio1.unlockCalls).toBe(0);
    await screen.findAllByText(/Ayrton · Renoude/i);
    fireEvent.pointerDown(window);
    fireEvent.keyDown(window, { key: 'Enter' });
    expect(audio1.unlockCalls).toBe(1);
    unmount();

    const audio2 = makeFakeAudio();
    const view2 = renderBoardWithFakeAudio({
      initialRoom: makeRoom('lobby', null, 1),
      client,
      audio: audio2,
    });
    await screen.findAllByText(/Ayrton · Renoude/i);
    fireEvent.keyDown(window, { key: ' ' });
    fireEvent.pointerDown(window);
    expect(audio2.unlockCalls).toBe(1);
    view2.unmount();
  });

  it('renders 🎵 and 🔊 toggles for both host and LAN viewers, persists to localStorage, and restores on remount', async () => {
    // 1. Non-host LAN viewer sees both toggles before host controls (which are absent)
    const { fakeAudio: audio1, unmount: unmount1 } = renderBoardWithFakeAudio({
      initialRoom: makeRoom('lobby', null, 1),
      isLoopback: false,
    });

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

    unmount1();

    // 2. Host localhost remount restores saved false states and places toggles before ⚙️ Anfitrião button
    const { fakeAudio: audio2, unmount: unmount2 } = renderBoardWithFakeAudio({
      initialRoom: makeRoom('lobby', null, 1),
      isLoopback: true,
    });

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

    unmount2();
  });

  it('restores musicMode to race on paused -> racing and seat_claim -> racing and triggers tryAutoUnlock()', async () => {
    const tryAutoUnlock = vi.fn();
    const audio = {
      ...makeFakeAudio(),
      tryAutoUnlock,
    };

    const { unmount } = renderBoardWithFakeAudio({
      initialRoom: makeRoom('paused', makeRace('paused'), 1),
      audio,
    });

    await waitFor(() => expect(audio.modes.at(-1)).toBe('paused'));
    await waitFor(() => expect(tryAutoUnlock).toHaveBeenCalled());

    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[0];

    act(() => {
      ws.open();
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: makeRoom('racing', makeRace('racing'), 2),
        events: [{ type: 'race_resumed', phase: 'racing' }],
      });
    });
    await waitFor(() => expect(audio.modes.at(-1)).toBe('race'));

    // seat_claim -> racing
    act(() => {
      ws.receive({
        type: 'snapshot',
        room: makeRoom('seat_claim', makeRace('paused'), 3),
      });
    });
    await waitFor(() => expect(audio.modes.at(-1)).toBe('lobby'));

    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 4,
        room: makeRoom('racing', makeRace('racing'), 4),
        events: [{ type: 'race_resumed', phase: 'racing' }],
      });
    });
    await waitFor(() => expect(audio.modes.at(-1)).toBe('race'));

    unmount();
  });

  it('ignores non-activation keys for unlock and re-unlocks when isRunning() becomes false after suspension', async () => {
    let running = false;
    const unlock = vi.fn(() => {
      running = true;
    });
    const audio = {
      ...makeFakeAudio(),
      unlock,
      isRunning: () => running,
    };

    const { unmount } = renderBoardWithFakeAudio({
      initialRoom: makeRoom('paused', makeRace('paused'), 1),
      audio,
    });

    await screen.findByRole('heading', { name: /Corrida Pausada/i });

    // Non-activation keys must NOT trigger unlock()
    fireEvent.keyDown(window, { key: 'Shift' });
    fireEvent.keyDown(window, { key: 'Tab' });
    fireEvent.keyDown(window, { key: 'Escape' });
    fireEvent.keyDown(window, { key: 'F11' });
    expect(unlock).not.toHaveBeenCalled();

    // Activation key unlocks audio
    fireEvent.keyDown(window, { key: 'Enter' });
    expect(unlock).toHaveBeenCalledTimes(1);

    // While running, additional clicks do not call unlock() redundantly
    fireEvent.pointerDown(window);
    expect(unlock).toHaveBeenCalledTimes(1);

    // Simulate AudioContext suspension during pause -> next gesture re-unlocks
    running = false;
    fireEvent.pointerDown(window);
    expect(unlock).toHaveBeenCalledTimes(2);

    unmount();
  });

  it('shows Ativar áudio hint when needsUserGesture() is true and hides it once audio unlocks', async () => {
    let needsGesture = true;
    const listeners = new Set<() => void>();
    const unlock = vi.fn(() => {
      needsGesture = false;
      for (const l of listeners) l();
    });
    const audio = {
      ...makeFakeAudio(),
      unlock,
      needsUserGesture: () => needsGesture,
      subscribe: (listener: () => void) => {
        listeners.add(listener);
        return () => listeners.delete(listener);
      },
    };

    const { unmount } = renderBoardWithFakeAudio({
      initialRoom: makeRoom('racing', makeRace('racing'), 1),
      audio,
    });

    const hintBtn = await screen.findByRole('button', { name: 'Ativar áudio' });
    expect(hintBtn).toBeInTheDocument();

    fireEvent.click(hintBtn);
    expect(unlock).toHaveBeenCalledTimes(1);
    await waitFor(() =>
      expect(screen.queryByRole('button', { name: 'Ativar áudio' })).not.toBeInTheDocument(),
    );

    unmount();
  });
});

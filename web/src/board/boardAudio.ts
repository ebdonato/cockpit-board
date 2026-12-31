export type MusicMode = 'off' | 'lobby' | 'race' | 'paused' | 'finished';

export type AudioCue =
  | 'engine'
  | 'brake'
  | 'collision'
  | 'gravel'
  | 'oil_spin'
  | 'lap_complete'
  | 'launch_dice'
  | 'launch_go'
  | 'launch_stall'
  | 'race_finish'
  | 'rain'
  | 'pit_stop'
  | 'abandon';

export interface AudioCueOptions {
  intensity?: number;
  variant?: 'low' | 'high';
}

export interface BoardAudio {
  playCue(cue: AudioCue, options?: AudioCueOptions): void;
  setMusicMode(mode: MusicMode): void;
  setMusicEnabled(enabled: boolean): void;
  setSfxEnabled(enabled: boolean): void;
  unlock(): void;
  tryAutoUnlock?(): void;
  isRunning?(): boolean;
  needsUserGesture?(): boolean;
  subscribe?(listener: () => void): () => void;
  dispose?(): void;
}

export type SfxAssetKey = AudioCue | `${AudioCue}:${NonNullable<AudioCueOptions['variant']>}`;

export interface WebBoardAudioOptions {
  musicUrl?: string;
  sfxPaths?: Partial<Record<SfxAssetKey, string>>;
  fetchImpl?: typeof fetch;
}

const DEFAULT_MUSIC_URL = '/audio/music.mp3';

const DEFAULT_SFX_PATHS: Partial<Record<SfxAssetKey, string>> = {
  engine: '/audio/sfx/engine.ogg',
  brake: '/audio/sfx/brake.ogg',
  collision: '/audio/sfx/collision-low.ogg',
  'collision:low': '/audio/sfx/collision-low.ogg',
  'collision:high': '/audio/sfx/collision-high.ogg',
  gravel: '/audio/sfx/gravel.ogg',
  oil_spin: '/audio/sfx/oil-spin.wav',
  lap_complete: '/audio/sfx/lap-complete.ogg',
  launch_dice: '/audio/sfx/launch-dice.ogg',
  launch_go: '/audio/sfx/launch-go.ogg',
  launch_stall: '/audio/sfx/launch-stall.ogg',
  race_finish: '/audio/sfx/race-finish.ogg',
  rain: '/audio/sfx/rain.ogg',
  pit_stop: '/audio/sfx/pit-stop.ogg',
  abandon: '/audio/sfx/abandon.ogg',
};

/** Gain hierarchy keeps background music well below SFX (SFX ~0.9). */
const MUSIC_GAIN_BY_MODE: Record<MusicMode, number> = {
  off: 0,
  finished: 0,
  lobby: 0.1,
  paused: 0.1,
  race: 0.25,
};

const SFX_MASTER_GAIN = 0.9;

type AudioContextConstructor = typeof AudioContext;

function getAudioContextConstructor(): AudioContextConstructor | null {
  if (typeof window === 'undefined') return null;
  const win = window as unknown as {
    AudioContext?: AudioContextConstructor;
    webkitAudioContext?: AudioContextConstructor;
  };
  return win.AudioContext ?? win.webkitAudioContext ?? null;
}

function clampIntensity(value: number | undefined): number {
  if (value === undefined || Number.isNaN(value)) return 1;
  return Math.max(0, Math.min(1, value));
}

async function fetchRawAudio(
  url: string,
  fetchFn: typeof fetch | undefined,
): Promise<ArrayBuffer | null> {
  if (!fetchFn) return null;
  try {
    const resp = await fetchFn(url);
    if (!resp.ok) return null;
    return await resp.arrayBuffer();
  } catch {
    return null;
  }
}

/**
 * Creates a Web Audio controller for the Tabuleiro.
 * Defers creating or resuming AudioContext until the first user gesture calls unlock(),
 * and silently absorbs fetch, HTTP, decode, or missing-API errors.
 */
export function createWebBoardAudio(options: WebBoardAudioOptions = {}): BoardAudio {
  const musicUrl = options.musicUrl ?? DEFAULT_MUSIC_URL;
  const sfxPaths: Partial<Record<SfxAssetKey, string>> = options.sfxPaths ?? DEFAULT_SFX_PATHS;
  const fetchFn: typeof fetch | undefined =
    options.fetchImpl ?? (typeof globalThis.fetch === 'function' ? globalThis.fetch.bind(globalThis) : undefined);

  let disposed = false;
  let unlocked = false;
  let resuming = false;
  let musicEnabled = true;
  let sfxEnabled = true;
  let musicMode: MusicMode = 'off';

  const stateListeners = new Set<() => void>();

  let ctx: AudioContext | null = null;
  let musicGainNode: GainNode | null = null;
  let sfxGainNode: GainNode | null = null;
  let musicSource: AudioBufferSourceNode | null = null;

  let rawMusicPromise: Promise<ArrayBuffer | null> | null = null;
  let musicBuffer: AudioBuffer | null = null;
  let decodingMusic = false;

  const rawSfxPromisesByUrl = new Map<string, Promise<ArrayBuffer | null>>();
  const sfxKeysByUrl = new Map<string, SfxAssetKey[]>();
  const sfxBuffers = new Map<SfxAssetKey, AudioBuffer>();
  let decodingSfxStarted = false;

  function notifyStateChange(): void {
    for (const listener of stateListeners) {
      try {
        listener();
      } catch {
        // Ignore subscriber errors.
      }
    }
  }

  function preloadRawAssets(): void {
    if (!rawMusicPromise) {
      rawMusicPromise = fetchRawAudio(musicUrl, fetchFn);
    }
    for (const [key, url] of Object.entries(sfxPaths) as Array<[SfxAssetKey, string | undefined]>) {
      if (!url) continue;
      if (!rawSfxPromisesByUrl.has(url)) {
        rawSfxPromisesByUrl.set(url, fetchRawAudio(url, fetchFn));
        sfxKeysByUrl.set(url, [key]);
      } else {
        sfxKeysByUrl.get(url)!.push(key);
      }
    }
  }

  // Preload raw bytes immediately (does not touch AudioContext).
  preloadRawAssets();

  function stopMusicSource(): void {
    if (!musicSource) return;
    const source = musicSource;
    musicSource = null;
    try {
      source.onended = null;
    } catch {
      // Ignore listener reset errors.
    }
    try {
      source.stop();
    } catch {
      // Ignore already-stopped source errors.
    }
    try {
      source.disconnect();
    } catch {
      // Ignore disconnect errors.
    }
  }

  function resumeContextIfNeeded(fromGesture = false): void {
    if (disposed || !ctx) return;
    const state = ctx.state as string;
    if (state === 'running' || state === 'closed') return;
    if (typeof ctx.resume !== 'function') return;
    if (resuming && !fromGesture) return;

    resuming = true;
    try {
      void Promise.resolve(ctx.resume())
        .then(() => {
          resuming = false;
          if (!disposed && ctx && ctx.state === 'running') {
            unlocked = true;
            void decodeMusicIfNeeded();
            void decodeSfxIfNeeded();
            syncMusic();
          }
          notifyStateChange();
        })
        .catch(() => {
          resuming = false;
          notifyStateChange();
        });
    } catch {
      resuming = false;
      notifyStateChange();
    }
  }

  function handleContextStateChange(): void {
    if (disposed || !ctx) return;
    if (ctx.state === 'running') {
      unlocked = true;
      void decodeMusicIfNeeded();
      void decodeSfxIfNeeded();
      syncMusic();
    }
    notifyStateChange();
  }

  function handleVisibilityChange(): void {
    if (disposed || typeof document === 'undefined') return;
    if (document.visibilityState !== 'visible') return;
    if (!unlocked || !ctx || (ctx.state as string) === 'running') return;
    if ((musicEnabled && MUSIC_GAIN_BY_MODE[musicMode] > 0) || sfxEnabled) {
      resumeContextIfNeeded(false);
    }
  }

  if (typeof document !== 'undefined' && typeof document.addEventListener === 'function') {
    document.addEventListener('visibilitychange', handleVisibilityChange);
  }

  function syncMusic(): void {
    if (disposed || !unlocked || !ctx || !musicGainNode) return;

    const targetGain = musicEnabled ? MUSIC_GAIN_BY_MODE[musicMode] : 0;
    musicGainNode.gain.value = targetGain;

    if (targetGain <= 0) {
      stopMusicSource();
      return;
    }

    resumeContextIfNeeded(false);

    if (!musicBuffer || musicSource) return;

    try {
      const source = ctx.createBufferSource();
      source.buffer = musicBuffer;
      source.loop = true;
      source.onended = () => {
        if (musicSource === source) {
          musicSource = null;
          if (!disposed && unlocked && ctx && ctx.state === 'running') {
            syncMusic();
          }
        }
      };
      source.connect(musicGainNode);
      source.start(0);
      musicSource = source;
    } catch {
      musicSource = null;
    }
  }

  async function decodeMusicIfNeeded(): Promise<void> {
    if (disposed || !ctx || musicBuffer || decodingMusic || !rawMusicPromise) return;
    decodingMusic = true;
    try {
      const raw = await rawMusicPromise;
      if (!raw || disposed || !ctx) return;
      // Copy buffer before decoding because decodeAudioData detaches the ArrayBuffer.
      musicBuffer = await ctx.decodeAudioData(raw.slice(0));
      if (!disposed) {
        syncMusic();
      }
    } catch {
      // Missing or corrupted audio never breaks the Tabuleiro.
    } finally {
      decodingMusic = false;
    }
  }

  async function decodeSfxIfNeeded(): Promise<void> {
    if (disposed || !ctx || decodingSfxStarted || rawSfxPromisesByUrl.size === 0) return;
    decodingSfxStarted = true;
    await Promise.all(
      Array.from(rawSfxPromisesByUrl.entries()).map(async ([url, rawPromise]) => {
        try {
          const raw = await rawPromise;
          if (!raw || disposed || !ctx) return;
          const decoded = await ctx.decodeAudioData(raw.slice(0));
          if (!disposed) {
            for (const key of sfxKeysByUrl.get(url) ?? []) {
              sfxBuffers.set(key, decoded);
            }
          }
        } catch {
          // Silently ignore individual SFX decode failures.
        }
      }),
    );
  }

  function ensureContext(): boolean {
    if (disposed) return false;
    if (ctx) return true;
    const AudioCtxCtor = getAudioContextConstructor();
    if (!AudioCtxCtor) return false;
    try {
      ctx = new AudioCtxCtor();
      ctx.addEventListener?.('statechange', handleContextStateChange);
      musicGainNode = ctx.createGain();
      musicGainNode.gain.value = 0;
      musicGainNode.connect(ctx.destination);

      sfxGainNode = ctx.createGain();
      sfxGainNode.gain.value = SFX_MASTER_GAIN;
      sfxGainNode.connect(ctx.destination);
      return true;
    } catch {
      ctx = null;
      musicGainNode = null;
      sfxGainNode = null;
      return false;
    }
  }

  return {
    unlock() {
      if (disposed) return;
      if (!ensureContext() || !ctx) return;
      unlocked = true;
      resumeContextIfNeeded(true);
      void decodeMusicIfNeeded();
      void decodeSfxIfNeeded();
      syncMusic();
      notifyStateChange();
    },

    tryAutoUnlock() {
      if (disposed || unlocked) return;
      if (!ensureContext() || !ctx) return;
      if (ctx.state === 'running') {
        unlocked = true;
        void decodeMusicIfNeeded();
        void decodeSfxIfNeeded();
        syncMusic();
        notifyStateChange();
        return;
      }
      resumeContextIfNeeded(false);
      notifyStateChange();
    },

    isRunning() {
      return Boolean(!disposed && unlocked && ctx && ctx.state === 'running');
    },

    needsUserGesture() {
      return Boolean(
        !disposed && ctx && (ctx.state as string) !== 'running' && (ctx.state as string) !== 'closed',
      );
    },

    subscribe(listener) {
      stateListeners.add(listener);
      return () => {
        stateListeners.delete(listener);
      };
    },

    playCue(cue, cueOptions) {
      if (disposed || !unlocked || !sfxEnabled || !ctx || !sfxGainNode) return;
      resumeContextIfNeeded(false);
      const variantKey: SfxAssetKey | null = cueOptions?.variant
        ? `${cue}:${cueOptions.variant}`
        : null;
      const buffer = (variantKey ? sfxBuffers.get(variantKey) : undefined) ?? sfxBuffers.get(cue);
      if (!buffer) return;
      try {
        const source = ctx.createBufferSource();
        source.buffer = buffer;

        const gainMultiplier = clampIntensity(cueOptions?.intensity);
        if (cue === 'engine' && source.playbackRate) {
          source.playbackRate.value = 0.75 + gainMultiplier * 0.55;
        }

        if (gainMultiplier < 1) {
          const cueGain = ctx.createGain();
          cueGain.gain.value = gainMultiplier;
          source.connect(cueGain);
          cueGain.connect(sfxGainNode);
        } else {
          source.connect(sfxGainNode);
        }
        source.start(0);
      } catch {
        // Ignore playback errors cleanly.
      }
    },

    setMusicMode(mode) {
      musicMode = mode;
      syncMusic();
    },

    setMusicEnabled(enabled) {
      musicEnabled = enabled;
      syncMusic();
    },

    setSfxEnabled(enabled) {
      sfxEnabled = enabled;
    },

    dispose() {
      if (disposed) return;
      disposed = true;
      if (typeof document !== 'undefined' && typeof document.removeEventListener === 'function') {
        document.removeEventListener('visibilitychange', handleVisibilityChange);
      }
      stopMusicSource();
      stateListeners.clear();
      try {
        ctx?.removeEventListener?.('statechange', handleContextStateChange);
      } catch {
        // Ignore listener removal errors.
      }
      try {
        musicGainNode?.disconnect();
        sfxGainNode?.disconnect();
      } catch {
        // Ignore disconnect errors.
      }
      musicGainNode = null;
      sfxGainNode = null;
      sfxBuffers.clear();
      musicBuffer = null;
      if (ctx && typeof ctx.close === 'function') {
        void ctx.close().catch(() => {});
      }
      ctx = null;
    },
  };
}

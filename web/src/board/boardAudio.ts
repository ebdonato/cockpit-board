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
  dispose?(): void;
}

export interface WebBoardAudioOptions {
  musicUrl?: string;
  sfxPaths?: Partial<Record<AudioCue, string>>;
  fetchImpl?: typeof fetch;
}

const DEFAULT_MUSIC_URL = '/audio/music.mp3';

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
  const sfxPaths = options.sfxPaths ?? {};
  const fetchFn: typeof fetch | undefined =
    options.fetchImpl ?? (typeof globalThis.fetch === 'function' ? globalThis.fetch.bind(globalThis) : undefined);

  let disposed = false;
  let unlocked = false;
  let musicEnabled = true;
  let sfxEnabled = true;
  let musicMode: MusicMode = 'off';

  let ctx: AudioContext | null = null;
  let musicGainNode: GainNode | null = null;
  let sfxGainNode: GainNode | null = null;
  let musicSource: AudioBufferSourceNode | null = null;

  let rawMusicPromise: Promise<ArrayBuffer | null> | null = null;
  let musicBuffer: AudioBuffer | null = null;
  let decodingMusic = false;

  const rawSfxPromises = new Map<AudioCue, Promise<ArrayBuffer | null>>();
  const sfxBuffers = new Map<AudioCue, AudioBuffer>();
  let decodingSfxStarted = false;

  function preloadRawAssets(): void {
    if (!rawMusicPromise) {
      rawMusicPromise = fetchRawAudio(musicUrl, fetchFn);
    }
    for (const [cue, url] of Object.entries(sfxPaths) as Array<[AudioCue, string | undefined]>) {
      if (url && !rawSfxPromises.has(cue)) {
        rawSfxPromises.set(cue, fetchRawAudio(url, fetchFn));
      }
    }
  }

  // Preload raw bytes immediately (does not touch AudioContext).
  preloadRawAssets();

  function stopMusicSource(): void {
    if (!musicSource) return;
    try {
      musicSource.stop();
    } catch {
      // Ignore already-stopped source errors.
    }
    try {
      musicSource.disconnect();
    } catch {
      // Ignore disconnect errors.
    }
    musicSource = null;
  }

  function syncMusic(): void {
    if (disposed || !unlocked || !ctx || !musicGainNode) return;

    const targetGain = musicEnabled ? MUSIC_GAIN_BY_MODE[musicMode] : 0;
    musicGainNode.gain.value = targetGain;

    if (targetGain <= 0) {
      stopMusicSource();
      return;
    }

    if (!musicBuffer || musicSource) return;

    try {
      const source = ctx.createBufferSource();
      source.buffer = musicBuffer;
      source.loop = true;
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
    if (disposed || !ctx || decodingSfxStarted || rawSfxPromises.size === 0) return;
    decodingSfxStarted = true;
    await Promise.all(
      Array.from(rawSfxPromises.entries()).map(async ([cue, rawPromise]) => {
        try {
          const raw = await rawPromise;
          if (!raw || disposed || !ctx) return;
          const decoded = await ctx.decodeAudioData(raw.slice(0));
          if (!disposed) {
            sfxBuffers.set(cue, decoded);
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
      if (ctx.state === 'suspended' && typeof ctx.resume === 'function') {
        void ctx.resume().catch(() => {});
      }
      void decodeMusicIfNeeded();
      void decodeSfxIfNeeded();
      syncMusic();
    },

    playCue(cue, cueOptions) {
      if (disposed || !unlocked || !sfxEnabled || !ctx || !sfxGainNode) return;
      const buffer = sfxBuffers.get(cue);
      if (!buffer) return;
      try {
        const source = ctx.createBufferSource();
        source.buffer = buffer;
        const intensity = clampIntensity(cueOptions?.intensity);
        if (intensity < 1) {
          const cueGain = ctx.createGain();
          cueGain.gain.value = intensity;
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
      stopMusicSource();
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

import { spawn, type ChildProcess } from 'node:child_process';
import { existsSync, mkdtempSync, rmSync } from 'node:fs';
import net from 'node:net';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

export interface RunningBinary {
  port: number;
  baseUrl: string;
  spectatorUrl: string;
  dataDir: string;
  shutdown: () => Promise<number>;
}

/** Brief view of `GET /api/v1/room` used by the specs to observe the Sala's state. */
export interface RoomSnapshotBrief {
  seq: number;
  phase: string;
  race?: {
    subphase?: string;
    activePilotId?: string;
    round?: number;
    cars: Array<{
      pilotId: string;
      name: string;
      gear: number;
      status: string;
      position: { q: number; r: number };
    }>;
  };
  pilots: Array<{ id: string; name: string; color: string; connected: boolean }>;
}

export async function fetchRoom(baseUrl: string): Promise<RoomSnapshotBrief> {
  const res = await fetch(`${baseUrl}/api/v1/room`);
  if (!res.ok) {
    throw new Error(`GET /api/v1/room status=${res.status}`);
  }
  return (await res.json()) as RoomSnapshotBrief;
}

async function pickFreePort(): Promise<number> {
  return new Promise((res, rej) => {
    const srv = net.createServer();
    srv.unref();
    srv.on('error', rej);
    srv.listen(0, '127.0.0.1', () => {
      const addr = srv.address();
      if (!addr || typeof addr === 'string') {
        srv.close();
        rej(new Error('failed to allocate free port'));
        return;
      }
      const { port } = addr;
      srv.close(() => res(port));
    });
  });
}

function resolveBinaryPath(): string {
  const fromEnv = process.env.COCKPIT_BINARY?.trim();
  if (fromEnv) {
    if (!existsSync(fromEnv)) {
      throw new Error(`COCKPIT_BINARY não encontrado em: ${fromEnv}`);
    }
    return fromEnv;
  }
  // e2e/package.json is "type": "module" → no __dirname; resolve from this module's URL.
  const repoRoot = fileURLToPath(new URL('../../', import.meta.url));
  const candidate = join(repoRoot, process.platform === 'win32' ? 'cockpit.exe' : 'cockpit');
  if (!existsSync(candidate)) {
    throw new Error(
      `Binário compilado não encontrado em ${candidate}. Compile o binário Go antes de rodar E2E ou defina COCKPIT_BINARY.`,
    );
  }
  return candidate;
}

export interface StartOptions {
  /** Fixed TCP port (default: a random free port). */
  port?: number;
  /** IPv4 advertised in the LAN QR Code (`--advertise-ip`), for deterministic URLs. */
  advertiseIp?: string;
}

export async function startRealCockpitBinary(options: StartOptions = {}): Promise<RunningBinary> {
  const binaryPath = resolveBinaryPath();
  const port = options.port ?? (await pickFreePort());
  const dataDir = mkdtempSync(join(tmpdir(), 'cockpit-e2e-'));
  const baseUrl = `http://localhost:${port}`;
  const spectatorUrl = `http://espectador.lan:${port}`;

  const args = ['--no-open', '--port', String(port), '--bind', '127.0.0.1', '--data-dir', dataDir];
  if (options.advertiseIp) {
    args.push('--advertise-ip', options.advertiseIp);
  }

  let logs = '';
  const child: ChildProcess = spawn(binaryPath, args, {
    stdio: ['ignore', 'pipe', 'pipe'],
    windowsHide: true,
  });
  child.stdout?.on('data', (chunk) => {
    logs += chunk.toString();
  });
  child.stderr?.on('data', (chunk) => {
    logs += chunk.toString();
  });

  const exitPromise = new Promise<number>((res) => {
    child.once('exit', (code) => res(code ?? 0));
  });

  // Poll GET /api/v1/info until ready.
  const deadline = Date.now() + 15_000;
  let ready = false;
  while (Date.now() < deadline) {
    if (child.exitCode !== null) {
      rmSync(dataDir, { recursive: true, force: true });
      throw new Error(`Binário encerrou prematuramente (code=${child.exitCode}):\n${logs}`);
    }
    try {
      const resp = await fetch(`${baseUrl}/api/v1/info`);
      if (resp.ok) {
        const info = (await resp.json()) as { app?: string };
        if (info.app === 'cockpit-digital') {
          ready = true;
          break;
        }
      }
    } catch {
      // retry
    }
    await new Promise((r) => setTimeout(r, 120));
  }

  if (!ready) {
    child.kill();
    rmSync(dataDir, { recursive: true, force: true });
    throw new Error(`Servidor real não respondeu em ${baseUrl}/api/v1/info em 15s:\n${logs}`);
  }

  return {
    port,
    baseUrl,
    spectatorUrl,
    dataDir,
    shutdown: async () => {
      try {
        await fetch(`${baseUrl}/api/v1/host/shutdown`, { method: 'POST' });
      } catch {
        // ignore if already shutting down
      }
      const code = await Promise.race([
        exitPromise,
        new Promise<number>((res) =>
          setTimeout(() => {
            child.kill();
            res(-1);
          }, 6_000),
        ),
      ]);
      rmSync(dataDir, { recursive: true, force: true });
      return code;
    },
  };
}

import { mkdirSync, readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import {
  expect,
  test,
  type Browser,
  type BrowserContext,
  type Page,
} from '@playwright/test';
import { fetchRoom, startRealCockpitBinary, type RunningBinary } from '../tests/binary';

// On-demand generator of the 5 real landing page captures (#27).
// Runs the real compiled Go binary (temporary data dir, no browser opened),
// stages deterministic states and writes PNGs to site/img/capturas/.
// Run: `cd e2e && bun run screenshots` (needs the compiled binary; see README).

const OUTPUT_DIR = fileURLToPath(new URL('../../site/img/capturas/', import.meta.url));
const FIXTURES_DIR = new URL('./fixtures/', import.meta.url);
const INTERLAGOS_TRACK = new URL('../../tracks/interlagos.track.json', import.meta.url);

// URL advertised in the QR Code: a fictitious LAN IP and the app's default port, so the
// QR and URL come out identical on every regeneration.
const ADVERTISE_IP = '192.168.0.42';
const PORT = Number(process.env.COCKPIT_SCREENSHOT_PORT ?? 8080);

// Neutral path shown instead of the real temporary data dir (which contains the OS user name).
const DISPLAY_DATA_DIR = 'C:\\Jogos\\CockpitDigital';

const DESKTOP = { width: 1280, height: 720 };
const MOBILE = { width: 390, height: 844 };

const RACE_FIXTURE = 'corrida-interlagos.save.json';
const PIT_STOP_FIXTURE = 'pit-stop-interlagos.save.json';

// Equipe button labels on the Painel de Controle join screen, by car color id.
const EQUIPE_LABELS: Record<string, string> = {
  red: 'Ferraro',
  yellow: 'Renoude',
  blue: 'Willano',
  black: 'Lutus',
};

interface SaveCar {
  pilotId: string;
  name: string;
  color: string;
  gridPosition: number;
}

function readFixture(fixtureName: string): Record<string, unknown> {
  return JSON.parse(readFileSync(new URL(fixtureName, FIXTURES_DIR), 'utf8')) as Record<string, unknown>;
}

/** The Pilotos of the Arquivo de Partida fixtures, in grid order, as they join the Lobby. */
const PILOTS = [...(readFixture(RACE_FIXTURE).state as { cars: SaveCar[] }).cars]
  .sort((a, b) => a.gridPosition - b.gridPosition)
  .map((car) => ({ id: car.pilotId, name: car.name, equipeLabel: EQUIPE_LABELS[car.color] }));

/** "Piloto · Equipe" as shown in pilot lists and standings (e.g. "Rubens · Lutus"). */
const pilotEquipe = (pilot: { name: string; equipeLabel: string }) =>
  `${pilot.name} · ${pilot.equipeLabel}`;

/** Builds a complete Arquivo de Partida: hand-written state + the official Interlagos Pista embedded. */
function buildSaveFile(fixtureName: string): string {
  const save = readFixture(fixtureName);
  save.track = JSON.parse(readFileSync(INTERLAGOS_TRACK, 'utf8'));
  return JSON.stringify(save);
}

async function loadSave(baseUrl: string, fixtureName: string): Promise<void> {
  const res = await fetch(`${baseUrl}/api/v1/host/save/load`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: buildSaveFile(fixtureName),
  });
  if (!res.ok) {
    throw new Error(`Falha ao carregar ${fixtureName}: ${res.status} ${await res.text()}`);
  }
  await expect.poll(async () => (await fetchRoom(baseUrl)).phase).toBe('seat_claim');
}

/** Retomada de Assentos: each Piloto claims their own car on the phone and the Anfitrião resumes. */
async function claimSeatsAndResume(baseUrl: string, pilotPages: Record<string, Page>): Promise<void> {
  for (const pilot of PILOTS) {
    const page = pilotPages[pilot.id];
    const claimed = page.waitForResponse(
      (resp) => resp.url().includes('/api/v1/session/claim') && resp.request().method() === 'POST',
    );
    await page.getByRole('button', { name: `Reivindicar ${pilot.name}` }).click();
    expect((await claimed).ok()).toBe(true);
  }
  const res = await fetch(`${baseUrl}/api/v1/host/resume`, { method: 'POST' });
  if (!res.ok) {
    throw new Error(`Falha ao retomar corrida: ${res.status} ${await res.text()}`);
  }
  await expect.poll(async () => (await fetchRoom(baseUrl)).phase).toBe('racing');
}

/** Replaces the real temporary data dir with a neutral path in network responses. */
async function hideDataDir(context: BrowserContext): Promise<void> {
  await context.route('**/api/v1/host/network**', async (route) => {
    const response = await route.fetch();
    const body = (await response.json()) as Record<string, unknown>;
    if (body.dataDir) body.dataDir = DISPLAY_DATA_DIR;
    if (body.effectiveDataDir) body.effectiveDataDir = DISPLAY_DATA_DIR;
    await route.fulfill({ response, json: body });
  });
}

async function newDesktopContext(browser: Browser): Promise<BrowserContext> {
  const context = await browser.newContext({ viewport: DESKTOP, deviceScaleFactor: 1 });
  await hideDataDir(context);
  return context;
}

async function newMobileContext(browser: Browser): Promise<BrowserContext> {
  return browser.newContext({
    viewport: MOBILE,
    deviceScaleFactor: 1,
    isMobile: true,
    hasTouch: true,
  });
}

/** Reads width × height from a PNG's IHDR header. */
function pngSize(buffer: Buffer): { width: number; height: number } {
  expect(buffer.subarray(1, 4).toString('ascii')).toBe('PNG');
  return { width: buffer.readUInt32BE(16), height: buffer.readUInt32BE(20) };
}

async function capture(
  page: Page,
  fileName: string,
  expected: { width: number; height: number },
): Promise<void> {
  // Let entry animations and fonts settle before freezing the screen.
  await page.evaluate(() => document.fonts.ready);
  await page.waitForTimeout(400);
  const buffer = await page.screenshot({
    path: `${OUTPUT_DIR}${fileName}`,
    animations: 'disabled',
    caret: 'hide',
  });
  expect(buffer.length).toBeGreaterThan(10_000);
  expect(pngSize(buffer)).toEqual(expected);
}

test.describe('Capturas da landing page — binário Go real', () => {
  let srv: RunningBinary;

  test.beforeAll(async () => {
    mkdirSync(OUTPUT_DIR, { recursive: true });
    srv = await startRealCockpitBinary({ port: PORT, advertiseIp: ADVERTISE_IP });
  });

  test.afterAll(async () => {
    if (srv) {
      await srv.shutdown();
    }
  });

  test('gera as 5 capturas oficiais', async ({ browser }) => {
    const boardCtx = await newDesktopContext(browser);
    const hostCtx = await newDesktopContext(browser);
    const pilotCtxs = await Promise.all(PILOTS.map(() => newMobileContext(browser)));

    try {
      const board = await boardCtx.newPage();
      await board.goto(`${srv.baseUrl}/`);
      await expect(board.getByText('Sincronizado').first()).toBeVisible();

      // 1. Lobby: 4 Pilotos join from their phones with exclusive Equipes (incl. Lutus, a new Equipe).
      const pilotPages: Record<string, Page> = {};
      for (const [i, pilot] of PILOTS.entries()) {
        const page = await pilotCtxs[i].newPage();
        await page.goto(`${srv.baseUrl}/play`);
        await page.getByPlaceholder('Ex.: Ayrton').fill(pilot.name);
        await page.getByRole('button', { name: pilot.equipeLabel }).click();
        await page.getByRole('button', { name: 'Entrar na Sala' }).click();
        await expect(page.getByText('Seu carro no Lobby')).toBeVisible();
        pilotPages[pilot.id] = page;
      }
      for (const pilot of PILOTS) {
        await expect(board.getByText(pilotEquipe(pilot)).first()).toBeVisible();
      }
      await expect(board.getByText('Conectado', { exact: true })).toHaveCount(PILOTS.length);
      await expect(board.getByText(`http://${ADVERTISE_IP}:${PORT}/play`).first()).toBeVisible();
      await capture(board, '03-tabuleiro-lobby-qr-code.png', DESKTOP);

      // 2. Race at Interlagos from a hand-written Arquivo de Partida
      //    (deterministic positions, weather and wear) + Retomada de Assentos.
      await loadSave(srv.baseUrl, RACE_FIXTURE);
      await claimSeatsAndResume(srv.baseUrl, pilotPages);

      const activeId = (await fetchRoom(srv.baseUrl)).race?.activePilotId;
      expect(activeId).toBe('piloto-ayrton');

      // Reload the Tabuleiro to drop the transient "Corrida retomada pelo Anfitrião" notice.
      await board.reload();
      await expect(board.locator('[data-dock-card="piloto-ayrton"]')).toHaveAttribute(
        'data-active-turn',
        'true',
      );
      await expect(board.locator('[data-banner-tone]')).toHaveCount(0);
      for (const pilot of PILOTS) {
        await expect(board.getByText(pilotEquipe(pilot)).first()).toBeVisible();
      }
      const active = pilotPages['piloto-ayrton'];

      // Pick gear + direction (without sliding): live ghost preview on the Tabuleiro.
      const legalGears = active.locator('g[data-gear-node][data-legal="true"]');
      await expect(legalGears.first()).toBeVisible();
      const intentPut = active.waitForResponse(
        (resp) => resp.url().includes('/api/v1/pilot/intent') && resp.request().method() === 'PUT',
      );
      await active.locator('g[data-gear-node="4"][data-legal="true"]').click();
      const fan = active.locator('section[aria-label="Leque direcional de movimento"] button');
      await fan.filter({ hasText: 'Livre' }).first().click();
      expect((await intentPut).status()).toBe(204);
      await expect(board.locator('g[data-layer="intent-preview"]')).toBeVisible();
      await expect(
        active.getByRole('slider', { name: 'Deslize para confirmar jogada' }),
      ).toHaveAttribute('aria-disabled', 'false');

      await capture(board, '01-tabuleiro-corrida-interlagos.png', DESKTOP);
      await capture(active, '02-painel-de-controle-turno-ativo.png', MOBILE);

      // 3. Anfitrião screen with the race in progress.
      const host = await hostCtx.newPage();
      await host.goto(`${srv.baseUrl}/host`);
      await expect(host.getByRole('heading', { name: 'Painel do Anfitrião' })).toBeVisible();
      await expect(host.getByText('Sincronizado')).toBeVisible();
      await expect(host.getByText(DISPLAY_DATA_DIR)).toBeVisible();
      await capture(host, '05-anfitriao-controle-da-corrida.png', DESKTOP);

      // 4. Pit-Stop in the Boxes: second Arquivo de Partida with the active car stopped in the Boxes.
      await loadSave(srv.baseUrl, PIT_STOP_FIXTURE);
      await claimSeatsAndResume(srv.baseUrl, pilotPages);
      const pitPilot = pilotPages['piloto-emerson'];
      const pitControls = pitPilot.locator('[aria-label="Modo Pit-Stop nos Boxes"]');
      await expect(pitControls).toBeVisible();
      // Tactical decision in progress: quick Pneus repair already switching to Biscoito (rain).
      const tyreRepair = pitControls.getByRole('button', { name: /^Reparar Pneus/ });
      await tyreRepair.click();
      await expect(tyreRepair).toHaveAttribute('aria-pressed', 'true');
      await expect(
        pitPilot.getByRole('slider', { name: 'Deslize para confirmar jogada' }),
      ).toHaveAttribute('aria-disabled', 'false');
      await capture(pitPilot, '04-painel-de-controle-pit-stop-boxes.png', MOBILE);
    } finally {
      await Promise.all([boardCtx.close(), hostCtx.close(), ...pilotCtxs.map((c) => c.close())]);
    }
  });
});

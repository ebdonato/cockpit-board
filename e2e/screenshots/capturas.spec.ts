import { mkdirSync, readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import {
  expect,
  test,
  type Browser,
  type BrowserContext,
  type Page,
} from '@playwright/test';
import { startRealCockpitBinary, type RunningBinary } from '../tests/binary';

// Gerador sob demanda das 5 capturas reais da landing page (#27).
// Executa o binário Go compilado real (diretório de dados temporário, sem abrir navegador),
// encena estados determinísticos e grava PNGs em site/img/capturas/.
// Rodar: `cd e2e && bun run screenshots` (requer o binário compilado; ver README).

const OUTPUT_DIR = fileURLToPath(new URL('../../site/img/capturas/', import.meta.url));
const FIXTURES_DIR = new URL('./fixtures/', import.meta.url);
const INTERLAGOS_TRACK = new URL('../../tracks/interlagos.track.json', import.meta.url);

// URL anunciada no QR Code: IP de LAN fictício e porta padrão do aplicativo, para que
// QR e URL saiam idênticos em toda regeneração.
const ADVERTISE_IP = '192.168.0.42';
const PORT = Number(process.env.COCKPIT_SCREENSHOT_PORT ?? 8080);

// Caminho neutro exibido no lugar do diretório temporário real (que contém o usuário do SO).
const DISPLAY_DATA_DIR = 'C:\\Jogos\\CockpitDigital';

const DESKTOP = { width: 1280, height: 720 };
const MOBILE = { width: 390, height: 844 };

interface PilotSeat {
  id: string;
  name: string;
  colorLabel: string;
}

// Mesmos Pilotos dos Arquivos de Partida em ./fixtures (ids, nomes e cores).
const PILOTS: PilotSeat[] = [
  { id: 'piloto-ayrton', name: 'Ayrton', colorLabel: 'Vermelho' },
  { id: 'piloto-nelson', name: 'Nelson', colorLabel: 'Amarelo' },
  { id: 'piloto-emerson', name: 'Emerson', colorLabel: 'Azul' },
  { id: 'piloto-rubens', name: 'Rubens', colorLabel: 'Verde' },
];

interface RoomBrief {
  phase: string;
  race?: { activePilotId?: string };
}

async function fetchRoom(baseUrl: string): Promise<RoomBrief> {
  const res = await fetch(`${baseUrl}/api/v1/room`);
  if (!res.ok) {
    throw new Error(`GET /api/v1/room status=${res.status}`);
  }
  return (await res.json()) as RoomBrief;
}

/** Monta um Arquivo de Partida completo: estado escrito à mão + Pista Interlagos oficial embutida. */
function buildSaveFile(fixtureName: string): string {
  const save = JSON.parse(readFileSync(new URL(fixtureName, FIXTURES_DIR), 'utf8')) as Record<
    string,
    unknown
  >;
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

/** Retomada de Assentos: cada Piloto reivindica o próprio carro no celular e o Anfitrião retoma. */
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

/** Substitui o diretório de dados temporário real por um caminho neutro nas respostas de rede. */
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

/** Lê largura × altura do cabeçalho IHDR de um PNG. */
function pngSize(buffer: Buffer): { width: number; height: number } {
  expect(buffer.subarray(1, 4).toString('ascii')).toBe('PNG');
  return { width: buffer.readUInt32BE(16), height: buffer.readUInt32BE(20) };
}

async function capture(
  page: Page,
  fileName: string,
  expected: { width: number; height: number },
): Promise<void> {
  // Deixa animações de entrada e fontes assentarem antes de congelar a tela.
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

      // 1. Lobby: 4 Pilotos entram pelo celular com cores exclusivas.
      const pilotPages: Record<string, Page> = {};
      for (const [i, pilot] of PILOTS.entries()) {
        const page = await pilotCtxs[i].newPage();
        await page.goto(`${srv.baseUrl}/play`);
        await page.getByPlaceholder('Ex.: Ayrton').fill(pilot.name);
        await page.getByRole('button', { name: pilot.colorLabel }).click();
        await page.getByRole('button', { name: 'Entrar na Sala' }).click();
        await expect(page.getByText('Seu carro no Lobby')).toBeVisible();
        pilotPages[pilot.id] = page;
      }
      for (const pilot of PILOTS) {
        await expect(board.getByText(pilot.name).first()).toBeVisible();
      }
      await expect(board.getByText('Conectado', { exact: true })).toHaveCount(PILOTS.length);
      await expect(board.getByText(`http://${ADVERTISE_IP}:${PORT}/play`).first()).toBeVisible();
      await capture(board, '03-tabuleiro-lobby-qr-code.png', DESKTOP);

      // 2. Corrida em Interlagos a partir de Arquivo de Partida escrito à mão
      //    (posições, clima e desgaste determinísticos) + Retomada de Assentos.
      await loadSave(srv.baseUrl, 'corrida-interlagos.partida.json');
      await claimSeatsAndResume(srv.baseUrl, pilotPages);

      const activeId = (await fetchRoom(srv.baseUrl)).race?.activePilotId;
      expect(activeId).toBe('piloto-ayrton');

      // Recarrega o Tabuleiro para descartar o aviso transitório "Corrida retomada pelo Anfitrião".
      await board.reload();
      await expect(board.locator('[data-dock-card="piloto-ayrton"]')).toHaveAttribute(
        'data-active-turn',
        'true',
      );
      await expect(board.locator('[data-banner-tone]')).toHaveCount(0);
      const active = pilotPages['piloto-ayrton'];

      // Escolhe marcha + direção (sem deslizar): prévia fantasma ao vivo no Tabuleiro.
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

      // 3. Tela do Anfitrião com a corrida em andamento.
      const host = await hostCtx.newPage();
      await host.goto(`${srv.baseUrl}/host`);
      await expect(host.getByRole('heading', { name: 'Painel do Anfitrião' })).toBeVisible();
      await expect(host.getByText('Sincronizado')).toBeVisible();
      await expect(host.getByText(DISPLAY_DATA_DIR)).toBeVisible();
      await capture(host, '05-anfitriao-controle-da-corrida.png', DESKTOP);

      // 4. Pit-Stop nos Boxes: segundo Arquivo de Partida com o carro ativo parado nos Boxes.
      await loadSave(srv.baseUrl, 'pit-stop-interlagos.partida.json');
      await claimSeatsAndResume(srv.baseUrl, pilotPages);
      const pitPilot = pilotPages['piloto-emerson'];
      const pitControls = pitPilot.locator('[aria-label="Modo Pit-Stop nos Boxes"]');
      await expect(pitControls).toBeVisible();
      // Decisão tática em andamento: reparo rápido dos Pneus já trocando para Biscoito (Chuva).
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

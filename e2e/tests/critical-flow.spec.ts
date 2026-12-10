import { readFileSync } from 'node:fs';
import { expect, test, type Locator, type Page } from '@playwright/test';
import { fetchRoom, startRealCockpitBinary, type RunningBinary } from './binary';

async function slideToConfirm(page: Page, slider: Locator): Promise<void> {
  await expect(slider).toHaveAttribute('aria-disabled', 'false');
  const box = await slider.boundingBox();
  if (!box) {
    throw new Error('SlideToConfirm bounding box unavailable');
  }
  const startX = box.x + 24;
  const endX = box.x + box.width - 10;
  const y = box.y + box.height / 2;

  await page.mouse.move(startX, y);
  await page.mouse.down();
  await page.mouse.move((startX + endX) / 2, y, { steps: 6 });
  await page.mouse.move(endX, y, { steps: 8 });
  await page.mouse.up();
}

async function selectLegalMoveAndObserveIntent(
  activePage: Page,
  localhostBoard: Page,
  spectatorBoard: Page,
): Promise<void> {
  // Wait for legal gear nodes in the SVG gear arc.
  const legalGears = activePage.locator('g[data-gear-node][data-legal="true"]');
  await expect(legalGears.first()).toBeVisible();

  // Prefer the highest legal gear >= 1 so the car moves cleanly along the straight.
  const count = await legalGears.count();
  let chosenGearIndex = count - 1;
  for (let i = count - 1; i >= 0; i--) {
    const val = Number(await legalGears.nth(i).getAttribute('data-gear-node'));
    if (val >= 1) {
      chosenGearIndex = i;
      break;
    }
  }

  // Intercept PUT /api/v1/pilot/intent to confirm real network round-trip.
  const intentPromise = activePage.waitForResponse(
    (resp) => resp.url().includes('/api/v1/pilot/intent') && resp.request().method() === 'PUT',
  );

  await legalGears.nth(chosenGearIndex).click();

  // Choose a direction from the directional fan (preferring 'Livre' when available).
  const dirButtons = activePage.locator('section[aria-label="Leque direcional de movimento"] button');
  await expect(dirButtons.first()).toBeVisible();
  const safeDir = dirButtons.filter({ hasText: 'Livre' });
  if ((await safeDir.count()) > 0) {
    await safeDir.first().click();
  } else {
    await dirButtons.first().click();
  }

  const intentResp = await intentPromise;
  expect(intentResp.status()).toBe(204);

  // Verify live intent preview renders simultaneously on BOTH localhost and LAN/spectator Boards!
  await expect(localhostBoard.locator('g[data-layer="intent-preview"]')).toBeVisible();
  await expect(spectatorBoard.locator('g[data-layer="intent-preview"]')).toBeVisible();

  // Confirm the move with a real pointer drag across the slide-to-confirm rail.
  const slider = activePage.getByRole('slider', { name: 'Deslize para confirmar jogada' });
  await slideToConfirm(activePage, slider);
}

test.describe('Cockpit Digital — Fluxo E2E completo contra o binário Go real', () => {
  let srv: RunningBinary;

  test.beforeAll(async () => {
    srv = await startRealCockpitBinary();
  });

  test.afterAll(async () => {
    if (srv) {
      const exitCode = await srv.shutdown();
      expect(exitCode).toBe(0);
    }
  });

  test('Lobby -> Equipes -> Largada (choose_tire + 2d6) -> turno com intent ao vivo e slider -> export/load save -> Retomada de Assentos -> continuação do turno', async ({
    browser,
  }) => {
    // 1. Open 4 isolated browser contexts:
    //    - Localhost Board (Anfitrião)
    //    - LAN/Spectator Board (non-localhost Host header -> isLoopback=false, zero host controls)
    //    - 2 Mobile Pilot Control Panels (390x844 viewport)
    const hostBoardCtx = await browser.newContext({
      viewport: { width: 1280, height: 720 },
      acceptDownloads: true,
    });
    const spectatorBoardCtx = await browser.newContext({
      viewport: { width: 1280, height: 720 },
    });
    const pilot1Ctx = await browser.newContext({
      viewport: { width: 390, height: 844 },
      hasTouch: true,
      isMobile: true,
    });
    const pilot2Ctx = await browser.newContext({
      viewport: { width: 390, height: 844 },
      hasTouch: true,
      isMobile: true,
    });

    try {
      const hostBoard = await hostBoardCtx.newPage();
      const spectatorBoard = await spectatorBoardCtx.newPage();
      const pilot1Page = await pilot1Ctx.newPage();
      const pilot2Page = await pilot2Ctx.newPage();

      // Open localhost Board and verify favicons & host controls exist.
      await hostBoard.goto(`${srv.baseUrl}/`);
      await expect(hostBoard.locator('link[rel="icon"][href="/favicon.svg"]')).toHaveCount(1);
      const faviconResp = await hostBoardCtx.request.get(`${srv.baseUrl}/favicon.svg`);
      expect(faviconResp.status()).toBe(200);
      await expect(hostBoard.getByRole('button', { name: /Anfitrião/ })).toBeVisible();
      await expect(hostBoard.getByRole('button', { name: /Iniciar Corrida/ })).toBeVisible();

      // Open LAN/Spectator Board and verify host controls are completely absent from DOM.
      await spectatorBoard.goto(`${srv.spectatorUrl}/`);
      await expect(spectatorBoard.locator('svg').first()).toBeVisible();
      await expect(spectatorBoard.getByRole('button', { name: /Anfitrião/ })).toHaveCount(0);
      await expect(spectatorBoard.getByRole('button', { name: /Iniciar Corrida/ })).toHaveCount(0);
      await expect(spectatorBoard.locator('[aria-label="Controles do Anfitrião"]')).toHaveCount(0);

      // Verify /host is strictly forbidden on non-localhost origin from inside spectator browser.
      const hostStatusOnLan = await spectatorBoard.evaluate(async () => {
        const res = await fetch('/host');
        return res.status;
      });
      expect(hostStatusOnLan).toBe(403);

      // 2. Lobby: 2 mobile Pilots join with exclusive Equipes.
      await pilot1Page.goto(`${srv.baseUrl}/play`);
      await pilot1Page.getByPlaceholder('Ex.: Ayrton').fill('Ayrton');
      await pilot1Page.getByRole('button', { name: 'Ferraro' }).click();
      await pilot1Page.getByRole('button', { name: 'Entrar na Sala' }).click();
      await expect(pilot1Page.getByText('Seu carro no Lobby')).toBeVisible();

      await pilot2Page.goto(`${srv.baseUrl}/play`);
      await pilot2Page.getByPlaceholder('Ex.: Ayrton').fill('Nelson');
      // Ferraro must already be marked taken/disabled!
      await expect(pilot2Page.getByRole('button', { name: 'Ferraro' })).toBeDisabled();
      await pilot2Page.getByRole('button', { name: 'Renoude' }).click();
      await pilot2Page.getByRole('button', { name: 'Entrar na Sala' }).click();
      await expect(pilot2Page.getByText('Seu carro no Lobby')).toBeVisible();

      // Both Boards display Ayrton and Nelson live in Lobby.
      await expect(hostBoard.getByText('Ayrton').first()).toBeVisible();
      await expect(hostBoard.getByText('Nelson').first()).toBeVisible();
      await expect(spectatorBoard.getByText('Ayrton').first()).toBeVisible();
      await expect(spectatorBoard.getByText('Nelson').first()).toBeVisible();

      // Lobby shows the Cockpit signature, and at the 16:9 reference resolution the QR code and
      // the "Aguardando Pilotos" list stay fully visible without scrolling the lobby card.
      for (const board of [hostBoard, spectatorBoard]) {
        const signature = board.getByRole('img', { name: 'Cockpit' });
        await expect(signature).toBeVisible();
        await expect(board.getByRole('img', { name: /QR code/i })).toBeInViewport({ ratio: 1 });
        await expect(
          board.getByRole('heading', { name: 'Aguardando Pilotos (1 a 6)' }),
        ).toBeInViewport({ ratio: 1 });
        await expect(board.getByText('Nelson').first()).toBeInViewport({ ratio: 1 });
        const lobbyCardScrolls = await signature.evaluate((el) => {
          let node = el.parentElement;
          while (node && getComputedStyle(node).overflowY !== 'auto') node = node.parentElement;
          return node ? node.scrollHeight > node.clientHeight : false;
        });
        expect(lobbyCardScrolls).toBe(false);
      }

      // Map pilotId -> mobile Page for dynamic grid order handling.
      const lobbySnap = await fetchRoom(srv.baseUrl);
      const ayrtonId = lobbySnap.pilots.find((p) => p.name === 'Ayrton')!.id;
      const nelsonId = lobbySnap.pilots.find((p) => p.name === 'Nelson')!.id;
      const pageByPilotId: Record<string, Page> = {
        [ayrtonId]: pilot1Page,
        [nelsonId]: pilot2Page,
      };

      // 3. Start Race (Host on localhost Board) -> Tire Selection (choose_tire) in grid order.
      await hostBoard.getByRole('button', { name: /Iniciar Corrida/ }).click();
      // The signature leaves the Board once the race starts, so it never competes with the Pista.
      await expect(hostBoard.getByRole('img', { name: 'Cockpit' })).toHaveCount(0);
      await expect(spectatorBoard.getByRole('img', { name: 'Cockpit' })).toHaveCount(0);

      for (let i = 0; i < 2; i++) {
        await expect
          .poll(async () => (await fetchRoom(srv.baseUrl)).race?.subphase)
          .toBe('tire_selection');
        const snap = await fetchRoom(srv.baseUrl);
        const activeId = snap.race!.activePilotId!;
        const activePage = pageByPilotId[activeId];
        const tireBtn = i === 0 ? 'SLICK' : 'BISCOITO';
        await activePage.getByRole('button', { name: new RegExp(tireBtn, 'i') }).click();
      }

      // 1st Weather Routine executes automatically -> start_rolls (2d6) in grid order.
      for (let i = 0; i < 2; i++) {
        await expect
          .poll(async () => (await fetchRoom(srv.baseUrl)).race?.subphase)
          .toBe('start_rolls');
        const snap = await fetchRoom(srv.baseUrl);
        const activeId = snap.race!.activePilotId!;
        const activePage = pageByPilotId[activeId];
        await activePage.getByRole('button', { name: /Largar \(rolar 2d6\)/ }).click();
      }

      // Wait for race phase to enter 'racing'.
      await expect.poll(async () => (await fetchRoom(srv.baseUrl)).phase).toBe('racing');

      // 4. First Racing Turn: Live intent preview (PUT /api/v1/pilot/intent) + Slide-to-Confirm!
      const beforeTurn1 = await fetchRoom(srv.baseUrl);
      const turn1PilotId = beforeTurn1.race!.activePilotId!;
      const turn1Seq = beforeTurn1.seq;

      await selectLegalMoveAndObserveIntent(
        pageByPilotId[turn1PilotId],
        hostBoard,
        spectatorBoard,
      );

      // Wait until seq increments and turn passes to the next pilot.
      await expect.poll(async () => (await fetchRoom(srv.baseUrl)).seq).toBeGreaterThan(turn1Seq);
      const afterTurn1 = await fetchRoom(srv.baseUrl);
      const turn2PilotId = afterTurn1.race!.activePilotId!;
      expect(turn2PilotId).not.toBe(turn1PilotId);

      // 5. Export Arquivo de Partida (*.save.json) from localhost Board ribbon!
      await hostBoard.getByRole('button', { name: /Anfitrião/ }).click();
      const ribbon = hostBoard.locator('[aria-label="Controles do Anfitrião"]');
      await expect(ribbon).toBeVisible();

      const [download] = await Promise.all([
        hostBoard.waitForEvent('download'),
        ribbon.getByRole('button', { name: /Exportar Arquivo de Partida/ }).click(),
      ]);
      expect(download.suggestedFilename()).toMatch(/^cockpit-interlagos-f1-.*\.save\.json$/);
      const savedFilePath = await download.path();
      if (!savedFilePath) {
        throw new Error('Download path for *.save.json was null');
      }
      const savedJson = JSON.parse(readFileSync(savedFilePath, 'utf8')) as {
        schemaVersion: number;
        state: { phase: string };
        track: { id: string };
        integrity?: { algorithm: string; digest: string };
      };
      expect(savedJson.schemaVersion).toBe(1);
      expect(savedJson.state.phase).toBe('racing');
      expect(savedJson.track.id).toBe('interlagos-f1');
      expect(savedJson.integrity?.algorithm).toBe('sha256');
      expect(savedJson.integrity?.digest).toMatch(/^[a-f0-9]{64}$/);

      // 6. Load that exact *.save.json back into the Sala -> transitions to Retomada de Assentos!
      const fileInput = ribbon.locator('input[aria-label="Carregar Arquivo de Partida"]');
      await fileInput.setInputFiles(savedFilePath);
      await ribbon.getByRole('button', { name: 'Confirmar Carregamento' }).click();

      await expect.poll(async () => (await fetchRoom(srv.baseUrl)).phase).toBe('seat_claim');

      // Both Boards AND both mobile controllers automatically transition to Retomada de Assentos!
      await expect(hostBoard.getByRole('heading', { name: 'Retomada de Assentos' })).toBeVisible();
      await expect(spectatorBoard.getByRole('heading', { name: 'Retomada de Assentos' })).toBeVisible();
      await expect(pilot1Page.getByRole('heading', { name: 'Retomada de Assentos' })).toBeVisible();
      await expect(pilot2Page.getByRole('heading', { name: 'Retomada de Assentos' })).toBeVisible();

      // Resume button is disabled until both active seats are claimed.
      const resumeBtn = hostBoard.getByRole('button', { name: /Retomar Corrida/ });
      await expect(resumeBtn).toBeDisabled();

      // Pilots reclaim their seats on their mobile browsers.
      await pilot1Page.getByRole('button', { name: 'Reivindicar Ayrton' }).click();
      await pilot2Page.getByRole('button', { name: 'Reivindicar Nelson' }).click();

      // Host clicks Retomar Corrida -> race resumes seamlessly!
      await expect(resumeBtn).toBeEnabled();
      await resumeBtn.click();

      await expect.poll(async () => (await fetchRoom(srv.baseUrl)).phase).toBe('racing');

      // 7. Continue Turn after Retomada de Assentos (verifying active turn + live intent + slide-to-confirm)!
      const resumedSnap = await fetchRoom(srv.baseUrl);
      const resumedActiveId = resumedSnap.race!.activePilotId!;
      expect(resumedActiveId).toBe(turn2PilotId);
      const resumedSeq = resumedSnap.seq;

      await selectLegalMoveAndObserveIntent(
        pageByPilotId[resumedActiveId],
        hostBoard,
        spectatorBoard,
      );

      await expect.poll(async () => (await fetchRoom(srv.baseUrl)).seq).toBeGreaterThan(resumedSeq);
    } finally {
      await Promise.all([
        hostBoardCtx.close(),
        spectatorBoardCtx.close(),
        pilot1Ctx.close(),
        pilot2Ctx.close(),
      ]);
    }
  });
});

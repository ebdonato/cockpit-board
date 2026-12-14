import { expect, test } from '@playwright/test';
import { startRealCockpitBinary, type RunningBinary } from './binary';

test.describe('Tabuleiro — Áudio e toggles 🎵/🔊 contra o binário Go real', () => {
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

  test('serves /audio/music.mp3 with HTTP 200, displays 🎵/🔊 toggles on localhost & LAN, persists state, and emits zero console/page errors', async ({
    browser,
  }) => {
    const hostCtx = await browser.newContext({ viewport: { width: 1280, height: 720 } });
    const spectatorCtx = await browser.newContext({ viewport: { width: 1280, height: 720 } });

    try {
      const hostPage = await hostCtx.newPage();
      const spectatorPage = await spectatorCtx.newPage();

      const consoleErrors: string[] = [];
      const pageErrors: string[] = [];

      for (const page of [hostPage, spectatorPage]) {
        page.on('console', (msg) => {
          if (msg.type() === 'error') {
            consoleErrors.push(msg.text());
          }
        });
        page.on('pageerror', (err) => {
          pageErrors.push(err.message);
        });
      }

      // 1. Verify /audio/music.mp3 is embedded and served with HTTP 200.
      const musicResp = await hostCtx.request.get(`${srv.baseUrl}/audio/music.mp3`);
      expect(musicResp.status()).toBe(200);
      const body = await musicResp.body();
      expect(body.byteLength).toBeGreaterThan(100_000);

      // 2. Load localhost and LAN spectator Boards and inspect toggles.
      await hostPage.goto(`${srv.baseUrl}/`);
      await spectatorPage.goto(`${srv.spectatorUrl}/`);

      for (const page of [hostPage, spectatorPage]) {
        const musicBtn = page.getByRole('button', { name: 'Música de fundo' });
        const sfxBtn = page.getByRole('button', { name: 'Efeitos sonoros' });
        await expect(musicBtn).toBeVisible();
        await expect(sfxBtn).toBeVisible();
        await expect(musicBtn).toHaveAttribute('aria-pressed', 'true');
        await expect(sfxBtn).toHaveAttribute('aria-pressed', 'true');
      }

      // 3. First gesture + toggle persistence across reload on host Board.
      const hostMusicBtn = hostPage.getByRole('button', { name: 'Música de fundo' });
      const hostSfxBtn = hostPage.getByRole('button', { name: 'Efeitos sonoros' });
      await hostMusicBtn.click();
      await hostSfxBtn.click();
      await expect(hostMusicBtn).toHaveAttribute('aria-pressed', 'false');
      await expect(hostSfxBtn).toHaveAttribute('aria-pressed', 'false');

      await hostPage.reload();
      await expect(hostPage.getByRole('button', { name: 'Música de fundo' })).toHaveAttribute(
        'aria-pressed',
        'false',
      );
      await expect(hostPage.getByRole('button', { name: 'Efeitos sonoros' })).toHaveAttribute(
        'aria-pressed',
        'false',
      );

      expect(consoleErrors).toEqual([]);
      expect(pageErrors).toEqual([]);
    } finally {
      await hostCtx.close();
      await spectatorCtx.close();
    }
  });
});

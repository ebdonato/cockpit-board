import { defineConfig } from '@playwright/test';

// Gerador sob demanda das capturas da landing page (site/img/capturas/).
// Fica fora de testDir './tests', então `playwright test` (CI) nunca o executa.
// Uso: `bun run screenshots` dentro de e2e/.
export default defineConfig({
  testDir: './screenshots',
  fullyParallel: false,
  workers: 1,
  retries: 0,
  timeout: 120_000,
  expect: {
    timeout: 15_000,
  },
  reporter: [['list']],
  outputDir: './test-results/screenshots',
  use: {
    headless: true,
    actionTimeout: 15_000,
    trace: 'retain-on-failure',
  },
  projects: [
    {
      name: 'chromium',
      use: {
        browserName: 'chromium',
        launchOptions: {
          args: ['--host-resolver-rules=MAP espectador.lan 127.0.0.1'],
        },
      },
    },
  ],
});

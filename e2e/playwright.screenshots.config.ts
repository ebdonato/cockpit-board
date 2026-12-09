import { defineConfig } from '@playwright/test';

// On-demand generator of the landing page captures (site/img/capturas/).
// Lives outside testDir './tests', so `playwright test` (CI) never runs it.
// Usage: `bun run screenshots` inside e2e/.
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

// The console's end-to-end tests (SH3): a real vault-server per spec, the web
// vault's build, Chromium. Run with `pnpm e2e`.
import { defineConfig, devices } from '@playwright/test';

export default defineConfig({
  testDir: './e2e',
  globalSetup: './e2e/global-setup.ts',
  fullyParallel: false,
  workers: 1,
  timeout: 90_000,
  expect: { timeout: 20_000 },
  reporter: [['list']],
  use: { ...devices['Desktop Chrome'], locale: 'en-US', trace: 'retain-on-failure' },
});

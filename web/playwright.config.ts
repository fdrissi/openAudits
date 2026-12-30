import { randomBytes } from 'node:crypto';
import { mkdtempSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { defineConfig, devices } from '@playwright/test';

// The built app with its own port, a new data folder and new secrets each time. The workers load this file
// too, and take the values the first run put in the environment.
process.env.E2E_DATA ??= mkdtempSync(join(tmpdir(), 'audit-e2e-'));
process.env.E2E_PASSWORD ??= randomBytes(16).toString('hex');
process.env.E2E_SECRET ??= randomBytes(32).toString('hex');

const address = '127.0.0.1:8091';
// A second server with 2,000 audits in it, for the speed limits and for what changes the account.
const largeAddress = '127.0.0.1:8092';
const phone = { width: 390, height: 844 };
const alone = ['settings.spec.ts', 'speed.spec.ts'];
const onLarge = { ...devices['Desktop Chrome'], viewport: phone, hasTouch: true, isMobile: true, baseURL: `http://${largeAddress}` };

const server = (address: string, folder: string, prepare: string) => ({
  command: `${prepare} && exec ./bin/audit serve 2> bin/${folder}.log`,
  cwd: '..',
  url: `http://${address}/api/health`,
  reuseExistingServer: false,
  gracefulShutdown: { signal: 'SIGTERM', timeout: 5000 } as const,
  env: {
    ADDR: address,
    APP_URL: `http://${address}`,
    DATA_DIR: join(process.env.E2E_DATA!, folder),
    APP_SECRET: process.env.E2E_SECRET!,
    SEED_PASSWORD: process.env.E2E_PASSWORD!,
  },
});

export default defineConfig({
  testDir: 'e2e',
  outputDir: 'test-results',
  fullyParallel: true,
  forbidOnly: true,
  reporter: 'list',
  globalTeardown: './e2e/teardown.ts',
  use: { baseURL: `http://${address}`, locale: 'en-GB', trace: 'retain-on-failure' },
  projects: [
    { name: 'chromium-390', use: { ...devices['Desktop Chrome'], viewport: phone, hasTouch: true, isMobile: true }, testIgnore: alone },
    { name: 'chromium-1280', use: { ...devices['Desktop Chrome'], viewport: { width: 1280, height: 900 } }, testIgnore: ['offline.spec.ts', 'actions-offline.spec.ts', 'send-offline.spec.ts', 'messages-offline.spec.ts', ...alone] },
    // Playwright takes pictures in WebKit with a style sheet of its own, which our content policy rightly refuses. And only
    // Chromium tells what a screen reader gets, and goes to links with the Tab key.
    { name: 'webkit-390', use: { ...devices['iPhone 13'], viewport: phone }, testIgnore: ['shots.spec.ts', 'pages.spec.ts', ...alone] },
    { name: 'settings', use: onLarge, testMatch: 'settings.spec.ts' },
    // After the others, so that nothing else keeps the computer busy.
    {
      name: 'speed',
      testMatch: 'speed.spec.ts',
      workers: 1,
      dependencies: ['chromium-390', 'chromium-1280', 'webkit-390', 'settings'],
      use: onLarge,
    },
  ],
  webServer: [
    server(address, 'e2e', './bin/audit seed'),
    server(largeAddress, 'e2e-large', './bin/audit seed && ./bin/audit bulk'),
  ],
});

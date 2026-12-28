import { defineConfig, devices } from '@playwright/test';

// The real binary (scripts/e2e-server.sh) against a scratch data directory and a scratch signal
// directory, on a port of its own so a developer's running copy is never touched. State is seeded and
// cleared through the API, the same doors the screen uses, so no fixtures bypass the server.
export const BASE_URL = 'http://localhost:18904';
// The server script's scratch signal directory: the settings spec takes the heartbeat away to see
// the "updater is not installed" state and puts it back.
export const SIGNAL_DIR = '/tmp/parcel-e2e-signal';

export default defineConfig({
  testDir: 'e2e',
  // One server and one library: the specs share it, so they run one at a time in a fixed order.
  fullyParallel: false,
  workers: 1,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 1 : 0,
  reporter: process.env.CI ? [['github'], ['list']] : [['list']],
  use: {
    baseURL: BASE_URL,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    reducedMotion: 'reduce',
    colorScheme: 'dark',
    // The house shell worker has its own conformance tests. Blocking it here lets Playwright hold an
    // upload request open in both browsers, which is how the uploading and Stop states are seen.
    serviceWorkers: 'block',
  },
  projects: [
    {
      name: 'chromium-phone',
      testIgnore: /desktop\.spec\.ts|responsive\.spec\.ts/,
      use: {
        ...devices['iPhone 13'],
        browserName: 'chromium',
        viewport: { width: 390, height: 844 },
      },
    },
    {
      name: 'webkit-phone',
      testIgnore: /desktop\.spec\.ts|responsive\.spec\.ts/,
      use: { ...devices['iPhone 13'], browserName: 'webkit' },
    },
    {
      name: 'chromium-desktop',
      testMatch: /desktop\.spec\.ts/,
      use: { browserName: 'chromium', viewport: { width: 1280, height: 800 } },
    },
    {
      name: 'chromium-responsive',
      testMatch: /responsive\.spec\.ts/,
      use: { browserName: 'chromium', viewport: { width: 390, height: 844 } },
    },
  ],
  webServer: {
    command: 'bash scripts/e2e-server.sh',
    url: `${BASE_URL}/healthz`,
    cwd: '..',
    reuseExistingServer: false,
    timeout: 120_000,
  },
});

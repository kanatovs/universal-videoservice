import { defineConfig } from '@playwright/test';

export default defineConfig({
  testDir: 'e2e',
  // Every call uses the one local LiveKit server and several video streams.
  workers: 1,
  timeout: 120_000,
  // Lists refresh every two seconds, and a rejoin may wait for the previous connection.
  expect: { timeout: 30_000 },
  // A retry would hide an unstable admission or reconnect.
  retries: 0,
  forbidOnly: !!process.env.CI,
  reporter: process.env.CI ? [['list'], ['github']] : 'list',
  use: {
    browserName: 'chromium',
    permissions: ['camera', 'microphone'],
    actionTimeout: 30_000,
    trace: 'retain-on-failure',
    launchOptions: {
      args: [
        '--use-fake-device-for-media-stream',
        '--use-fake-ui-for-media-stream',
        // The synthetic camera sometimes disappears with GPU acceleration.
        '--disable-gpu',
      ],
    },
  },
});

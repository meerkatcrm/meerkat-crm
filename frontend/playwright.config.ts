import { defineConfig, devices } from '@playwright/test';

/**
 * Playwright configuration for Meerkat CRM E2E tests.
 * 
 * Run tests with: npx playwright test
 * Run with UI:    npx playwright test --ui
 * Run specific:   npx playwright test auth.spec.ts
 */
export default defineConfig({
  testDir: './e2e',
  
  fullyParallel: true,

  // Fail the build on CI if you accidentally left test.only in the source code
  forbidOnly: !!process.env.CI,

  // Retry on CI only
  retries: process.env.CI ? 1 : 0,

  // Tests authenticate once via the `setup` project and reuse the saved
  // storageState, so they no longer log in through the UI on every test.
  // That removes the serial-login bottleneck that forced workers: 1. We still
  // cap workers on CI to keep SQLite write contention predictable.
  workers: process.env.CI ? 2 : undefined,

  // On CI, `github` marks each failed attempt on the line that failed and names the flaky
  // tests (passed on the retry) in a notice: without it a green run hides them.
  reporter: [
    ['html', { open: 'never' }],
    ['list'],
    ...(process.env.CI ? [['github'] as const] : []),
  ],
  
  // Shared settings for all projects
  use: {
    baseURL: process.env.PLAYWRIGHT_BASE_URL ?? 'http://localhost:7300',
    
    // Trace the first run of each test and keep it if that run fails: a flaky test then
    // leaves the trace of the attempt that failed, not of the retry that passed.
    trace: 'retain-on-first-failure',
    
    screenshot: 'only-on-failure',
    video: 'on-first-retry',
  },

  projects: [
    // Authenticates once and writes playwright/.auth/user.json.
    {
      name: 'setup',
      testMatch: /.*\.setup\.ts/,
    },
    // All other specs reuse the saved auth state. Specs that need a
    // logged-out state (e.g. auth.spec.ts) opt out via test.use({ storageState }).
    {
      name: 'chromium',
      use: {
        ...devices['Desktop Chrome'],
        storageState: 'playwright/.auth/user.json',
      },
      dependencies: ['setup'],
      testIgnore: /.*\.setup\.ts/,
    },
  ],

  // Global setup for test data seeding
  globalSetup: './e2e/global-setup.ts',

  timeout: 30000,
  expect: {
    timeout: 5000,
  },
});

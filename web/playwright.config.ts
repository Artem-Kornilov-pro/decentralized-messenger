import { defineConfig, devices } from '@playwright/test'

// Without E2E_BASE_URL the tests start their own in-memory node and serve the built app.
// Set it to run them against a stack that is already up, e.g. the compose one.
const externalUrl = process.env.E2E_BASE_URL

export default defineConfig({
  testDir: './e2e',
  // All tests share one client address, and with it one rate limit.
  workers: 1,
  timeout: 60_000,
  expect: { timeout: 15_000 },
  forbidOnly: !!process.env.CI,
  reporter: 'list',
  use: {
    ...devices['Desktop Chrome'],
    baseURL: externalUrl ?? 'http://localhost:5174',
    locale: 'en-US',
    trace: 'retain-on-failure',
  },
  webServer: externalUrl
    ? undefined
    : [
        {
          command: 'go run ./cmd/messenger -addr 127.0.0.1:8090 -rate-limit-rps 0',
          cwd: '..',
          url: 'http://127.0.0.1:8090/healthz',
          timeout: 120_000,
          stderr: 'ignore', // request logs
        },
        {
          command: 'npm run build && npx vite preview --port 5174 --strictPort',
          env: { API_PROXY_TARGET: 'http://127.0.0.1:8090' },
          url: 'http://localhost:5174',
        },
      ],
})

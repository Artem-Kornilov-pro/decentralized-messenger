import { defineConfig, devices } from '@playwright/test'

// Without E2E_BASE_URL the tests start their own in-memory node and serve the built app.
// Set it to run them against a stack that is already up, e.g. the compose one.
const externalUrl = process.env.E2E_BASE_URL

/** Starts a node and a server for the built app in front of it. */
function serve(webPort: number, nodePort: number, nodeFlags = '', webFlags = '') {
  return [
    {
      command: `go run ./cmd/messenger -addr 127.0.0.1:${nodePort} -rate-limit-rps 0 ${nodeFlags}`,
      cwd: '..',
      url: `http://127.0.0.1:${nodePort}/healthz`,
      timeout: 120_000,
      stderr: 'ignore' as const, // request logs
    },
    {
      command: `npx vite preview --port ${webPort} --strictPort ${webFlags}`,
      env: { API_PROXY_TARGET: `http://127.0.0.1:${nodePort}` },
      url: `http://localhost:${webPort}`,
    },
  ]
}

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
        ...serve(5174, 8090),
        // The mirror of mirror.spec.ts. Vite refuses a second server for the same
        // project unless told that it is intended.
        ...serve(5175, 8091, '-mirror-of http://127.0.0.1:8090', '--bypass-lock'),
      ],
})

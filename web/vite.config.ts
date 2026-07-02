import { defineConfig } from 'vitest/config'
import react from '@vitejs/plugin-react'

// The Go API node (cmd/messenger) listens on :8080 by default. Proxying it
// here makes the dev server same-origin from the browser's point of view, so
// no CORS configuration is needed on the backend for local development.
// API_PROXY_TARGET overrides the target host — e.g. "http://messenger:8080"
// when this dev server runs as a Docker Compose service alongside the node.
const apiProxyTarget = process.env.API_PROXY_TARGET ?? 'http://localhost:8080'

export default defineConfig({
  plugins: [react()],
  server: {
    proxy: {
      '/chats': { target: apiProxyTarget, ws: true },
      '/keys': apiProxyTarget,
      '/healthz': apiProxyTarget,
    },
  },
  // Default environment is Node (vitest's default) so the WebCrypto-backed
  // ed25519 tests use Node's native crypto.subtle. Tests that need
  // localStorage/DOM opt into jsdom per-file via a `@vitest-environment
  // jsdom` pragma — jsdom's crypto.subtle runs typed arrays in a different
  // realm, which breaks @noble/ed25519's instanceof checks if applied
  // globally.
  test: {
    setupFiles: ['./src/setupTests.ts'],
  },
})

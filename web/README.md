# Web client

React and TypeScript single-page app for the messenger. It signs, encrypts and
verifies everything in the browser; the server is treated as untrusted.

```bash
npm install
npm run dev     # http://localhost:5173, expects a node on :8080
npm test
npm run test:e2e  # browser tests; run `npx playwright install chromium` once
npm run lint
npm run build
```

Start a node first with `go run ./cmd/messenger` from the repository root.

| Folder | Contents |
|--------|----------|
| `src/identity` | Name, Ed25519 key pair and fingerprint, encrypted backups |
| `src/chats` | List of joined chats, invitation links |
| `src/contacts` | Which key uses which name, and warnings about impostors |
| `src/chat` | Messages, attachments, encryption key panel, verification |
| `src/crypto` | Signing, AES-GCM, hash chain and Merkle proof checks |
| `src/api` | HTTP client and WebSocket stream |
| `src/i18n` | English and Russian texts |

`src/crypto` must produce exactly the bytes that the Go code signs and hashes.
`src/crypto/testdata/interop.json` holds shared test vectors, which both test
suites check.

Everything the client remembers lives in local storage under `messenger.*`.

In production the app is built by `Dockerfile` and served by nginx, configured
in `nginx.conf.template`.

# Decentralized Messenger

[![CI](https://github.com/Artem-Kornilov-pro/decentralized-messenger/actions/workflows/ci.yml/badge.svg)](https://github.com/Artem-Kornilov-pro/decentralized-messenger/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

A messenger that does not ask you to trust its server. Messages are signed and
encrypted in the browser, stored in a tamper-evident log, and checked again by
every reader. The backend is written in Go, the frontend in React and
TypeScript.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/chat-dark.png">
  <img src="docs/images/chat-light.png" alt="A chat with encrypted, verified messages and a photo">
</picture>

## Features

- **Signed messages.** Every message carries an Ed25519 signature made in the
  browser. Private keys never leave it.
- **End-to-end encryption.** Text, photos (up to 10 MiB) and videos (up to
  50 MiB) are encrypted with AES-256-GCM. The server stores only ciphertext.
- **Tamper-evident history.** Entries form a hash chain, and every 100 messages
  are sealed with a Merkle root.
- **Protection against omission.** Authors also sign the last entry they had
  read, and the browser remembers how far it got. A server that drops or
  rewrites messages people have seen is caught.
- **Verification on the client.** The browser checks each message it shows, can
  check a whole chat, and can verify a Merkle proof for a single message.
- **Invitation links.** One click creates an encrypted chat with an unguessable
  ID. The link carries the key after `#`, the part browsers never send to the
  server.
- **Known contacts.** The browser remembers which key uses which name and warns
  when somebody else turns up under it, even with look-alike letters.
- **Encrypted backups** move an identity, its chats and contacts to another
  browser.
- **Live updates** over WebSocket, with automatic reconnection.
- **Mirror nodes.** Anyone can run a node that keeps its own verified copy of
  the chats its users open. The copy survives if the main node disappears, and a
  mirror refuses history the main node has rewritten.
- **Several nodes** can also share one database to serve the same chats at once.
- **English and Russian** interface, light and dark theme, mobile layout.

## Quick start

You need Docker with Compose.

```bash
git clone https://github.com/Artem-Kornilov-pro/decentralized-messenger.git
cd decentralized-messenger
docker compose up --build
```

Open http://localhost:8000. The first start takes about a minute while ScyllaDB
initialises.

To try a conversation, open a second browser profile or a private window:

1. Pick a name, press **New private chat**, then **Invite** to copy a link.
2. Open the link in the second window, pick another name and join.

`make compose-down` stops the stack and keeps the data; `make compose-clean`
deletes the data too.

### Without Docker

You need Go 1.26+ and Node.js 22+. This keeps everything in memory, so messages
are lost when the node stops.

```bash
go run ./cmd/messenger          # API on http://localhost:8080
cd web && npm install && npm run dev   # UI on http://localhost:5173 (second terminal)
```

`go run ./cmd/messenger -demo` signs, chains, verifies and syncs a few messages
in the terminal without starting a server.

## How it works

```mermaid
flowchart LR
  A[Browser<br>sign, encrypt, verify] -->|HTTP| W[nginx]
  W --> N1[Node]
  W -.WebSocket.-> A
  N1 -->|log, snapshots| S[(ScyllaDB)]
  N1 -->|snapshot cache| R[(Redis)]
  N1 <-->|events| Q[[RabbitMQ]]
  Q <--> N2[Other nodes]
  N2 --> S
  N1 <-->|HTTP, WebSocket| M[Mirror node]
  M --> MS[(Its own database)]
```

1. The browser encrypts the content, signs the ciphertext and sends the result.
2. A node checks the signature and appends the message together with the hash of
   the previous entry.
3. After every 100 messages it stores a snapshot: the Merkle root of that range.
4. The node announces the new entry. Browsers fetch it, verify it and only then
   decrypt it.

[docs/architecture.md](docs/architecture.md) covers the data flow, the storage
layout and behaviour under failure. [docs/api.md](docs/api.md) describes the
HTTP API.

## What is protected and what is not

| Situation | Result |
|-----------|--------|
| The server or database alters a message | Detected: the signature and entry hash no longer match |
| Someone posts under another person's key | Rejected: they cannot produce the signature |
| A message is replayed or copied to another chat | Rejected: the message and chat IDs are signed |
| The server drops a message and rebuilds the hashes | Detected by anyone who had read it, and by everyone once someone who had read it writes again |
| The server reads an encrypted message | Impossible without the chat key |

This is a learning project and has not been audited. Its known limits:

- **Unseen messages can be withheld.** A server can hide a new message from
  people who have not read it yet, until someone who has read it replies.
- **Names are not unique.** Anyone can call themselves "alice". You are warned if
  you already know another alice, but only comparing keys in person proves who
  the first one is: click the code next to the name.
- **Chats have no access control.** Anyone who knows a chat ID can read its
  unencrypted messages and post to it. Private chats get a random ID and a key;
  a chat with an ID you made up has neither.
- **Keys are simple.** Whoever has the invitation link can read the chat, past
  messages included. The key does not rotate, and there is no forward secrecy.
  Keys are kept unencrypted in the browser's local storage.
- **Metadata is visible.** The server sees names, times, file names and sizes.
- **One node orders the messages.** Mirrors keep independent copies, but new
  messages go through the main node, and there is no automatic failover. To take
  over, restart a mirror without `MIRROR_OF`.

Browsers offer the required cryptography only on `localhost` and over HTTPS, so
put a TLS proxy in front before opening the app from another machine.

## Configuration

Without any settings a node keeps everything in memory. Each variable below
switches on one production adapter or option.

| Variable | Purpose |
|----------|---------|
| `SCYLLA_HOSTS` | Comma-separated ScyllaDB hosts |
| `SCYLLA_KEYSPACE` | Keyspace, created if missing (default `messenger`) |
| `SCYLLA_REPLICATION_FACTOR` | Replication factor for a new keyspace (default `1`) |
| `REDIS_ADDR`, `REDIS_PASSWORD` | Redis for the snapshot cache |
| `RABBITMQ_URL` | RabbitMQ for events between nodes |
| `MIRROR_OF` | URL of a node to follow; makes this node its mirror |
| `TRUSTED_PROXIES` | IPs or CIDRs whose `X-Forwarded-For` is believed |
| `LOG_FORMAT` | `json` for structured logs, otherwise plain text |

| Flag | Purpose |
|------|---------|
| `-addr` | Listen address (default `:8080`) |
| `-rate-limit-rps`, `-rate-limit-burst` | Requests per client IP (default `5` per second, burst `20`); `0` requests per second turns the limit off |
| `-mirror-of`, `-trusted-proxies` | Same as `MIRROR_OF` and `TRUSTED_PROXIES` |
| `-healthcheck` | Probe a running node and exit, for container health checks |

Behind a reverse proxy, set `TRUSTED_PROXIES` to its address. Otherwise all
clients share one rate limit.

## Running a mirror

```bash
docker compose --profile mirror up --build
```

This starts a second node at http://localhost:8001 that follows the first one and
stores its own copy. Open an invitation link from port 8000 with the port changed
to 8001, and the two sides talk through different nodes. Then stop the main node
with `docker compose stop messenger`: the chat stays readable on the mirror.

To mirror a node elsewhere, set `MIRROR_OF=https://its-address`. Its operator can
add your mirror to `TRUSTED_PROXIES`, so that your users do not share one rate
limit.

## Monitoring

```bash
docker compose --profile monitoring up --build
```

This adds Grafana on http://localhost:3000 with a dashboard of request rates,
latency, errors and logs. Request logs never contain chat IDs.

![Grafana dashboard](docs/images/grafana.png)

## Development

```bash
make check              # format, vet, build and test the backend
make web-check          # lint, test and build the frontend
make test-integration   # run the Go tests against ScyllaDB, Redis and RabbitMQ
make test-e2e           # drive the app in a real browser
make help               # everything else
```

```
cmd/messenger/      node entry point
internal/
  models/           messages, log entries, snapshots
  crypto/           Ed25519 signatures, AES-256-GCM
  merkle/           Merkle roots and inclusion proofs
  chatlog/          append, verify, snapshot, sync
  mirror/           copying chats from another node
  storage/          in-memory and ScyllaDB
  cache/            in-memory and Redis
  broker/           in-memory and RabbitMQ
  ratelimit/        per-client token bucket
  service/          use cases behind the API
  api/              HTTP and WebSocket
web/                React frontend
docker/             node image and monitoring configuration
```

CI runs all of these checks and starts the complete stack on every pull request.

## License

[MIT](LICENSE) © 2026 Artem Kornilov

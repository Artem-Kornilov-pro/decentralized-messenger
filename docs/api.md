# HTTP API

The node exposes a small JSON API over HTTP. All examples assume it is running
locally:

```bash
go run ./cmd/messenger -addr :8080
# or: make run
```

Set a base URL for the snippets below:

```bash
BASE=http://localhost:8080
```

In the Docker stack, http://localhost:8000 serves the web client and proxies
only `/chats/`; the node itself is on port 8080.

## Conventions

- All request and response bodies are JSON.
- **Binary fields are base64-encoded strings** in JSON. This applies to
  `public_key`, `content_key`, and a message's `content`, `public_key`, and
  `signature`.
- **Clients sign locally and never send a private key to a server.** Build a
  message with `models.NewMessage(...)`, sign it with `crypto.SignMessage`,
  then POST the result to `/messages`, `/photos`, or `/videos` — see those
  sections below for a worked example. The `/keys` and `/keys/content`
  endpoints exist only as a local convenience for minting test identities;
  they are unrelated to sending and never used by the send endpoints.
- `chatID` is any string you choose; chats are created implicitly on first
  message. The `chat_id` you signed must match the `chatID` in the URL — the
  server binds it from the path, so a message signed for a different chat
  fails verification (`422`).

## Endpoints

| Method | Path | Purpose |
|--------|------|---------|
| `GET`  | `/healthz` | Liveness probe |
| `POST` | `/keys` | Generate an Ed25519 key pair (dev only) |
| `POST` | `/keys/content` | Generate a symmetric content key (dev only) |
| `POST` | `/chats/{chatID}/messages` | Append a pre-signed text message |
| `GET`  | `/chats/{chatID}/messages` | List history (paginated) |
| `GET`  | `/chats/{chatID}/messages/{sequence}` | Fetch one message by sequence |
| `GET`  | `/chats/{chatID}/messages/{sequence}/proof` | Merkle inclusion proof |
| `GET`  | `/chats/{chatID}/messages/{sequence}/verify` | Verify one message |
| `POST` | `/chats/{chatID}/photos` | Append a pre-signed, encrypted photo |
| `POST` | `/chats/{chatID}/videos` | Append a pre-signed, encrypted video |
| `GET`  | `/chats/{chatID}/hashes` | List entry hashes without content |
| `GET`  | `/chats/{chatID}/verify` | Verify full chat integrity |
| `GET`  | `/chats/{chatID}/sync` | Catch-up bundle for a new participant |
| `GET`  | `/chats/{chatID}/ws` | WebSocket stream of new-entry/snapshot events |

---

### `GET /healthz`

```bash
curl -s $BASE/healthz
# {"status":"ok"}
```

### `POST /keys`

Mint an Ed25519 key pair (base64 fields).

```bash
curl -s -X POST $BASE/keys
# {"public_key":"<base64>","private_key":"<base64>"}
```

### `POST /keys/content`

Mint a 32-byte AES-256 content key for encrypting messages, photos and videos.
The web client generates its keys in the browser and never calls this.

```bash
curl -s -X POST $BASE/keys/content
# {"content_key":"<base64>"}
```

---

### `POST /chats/{chatID}/messages`

Append a text message you have already signed locally. `content_type` must be
`text/plain` and the plaintext is capped at 64 KiB. The body is stored **as-is**;
to keep it private, encrypt it with the chat's content key and set `encrypted`,
exactly as in the photo/video flow.

The request body is a complete `SignedMessage` (see the response shape
below): `schema_version`, `message_id`, `chat_id`, `sender_id`, `content`
(base64), `content_type`, `filename` (optional), `encrypted`, `timestamp`,
`seen` (optional), `public_key`, and `signature` — all base64 for binary fields. Since
`curl`/`jq` cannot compute an Ed25519 signature, build and sign it in Go:

```go
priv, pub, _ := crypto.GenerateKeyPair() // a real client persists this key pair locally

msg := models.NewMessage("demo", "alice", pub, []byte("hello"), models.ContentTypeText, "", false)
msg = crypto.SignMessage(msg, priv)

body, _ := json.Marshal(msg)
http.Post(BASE+"/chats/demo/messages", "application/json", bytes.NewReader(body))
```

`seen` is the last entry you have read, as `{"sequence": 4, "entry_hash": "…"}`;
set `msg.Seen` before signing. Leave it out only if you have read nothing. If the
node does not have that entry it answers `409`: either the reference is wrong, or
the node has lost or changed history you have already read.

`timestamp` must not be finer than a millisecond, because that is what storage
keeps. A `message_id` is accepted once per chat: sending the same message again
returns `409`, so retrying after a lost response is safe.

Response `201 Created` — a log entry:

```json
{
  "sequence": 0,
  "message": {
    "schema_version": 2,
    "message_id": "…",
    "chat_id": "demo",
    "sender_id": "alice",
    "content": "<base64>",
    "content_type": "text/plain",
    "encrypted": false,
    "timestamp": "2026-06-20T12:00:00Z",
    "public_key": "<base64>",
    "signature": "<base64>"
  },
  "prev_hash": "0000…0000",
  "entry_hash": "08ded891e4fa6408…"
}
```

### `GET /chats/{chatID}/messages`

Paginated history, oldest first. Query params:

- `from` (start sequence, default `0`) and `limit` (default `50`, max `200`), or
- `tail` (max `200`) for the last messages of the chat.

```bash
curl -s "$BASE/chats/demo/messages?from=0&limit=50"
curl -s "$BASE/chats/demo/messages?tail=50"
```

```json
{
  "messages": [ /* log entries */ ],
  "next_from": 50      // cursor for the next page, or null at the end
}
```

A page also ends early once it holds 32 MiB of content, so always follow
`next_from` rather than counting messages.

### `GET /chats/{chatID}/hashes`

Entry hashes in order, without any content. Query params: `from` (default `0`)
and `limit` (default and maximum `1000`). Use it to check that the entry you read
last is still in place, or to compare two nodes.

```bash
curl -s "$BASE/chats/demo/hashes?from=41&limit=1"
# {"hashes":["08ded891e4fa6408…"],"next_from":42}
```

A page shorter than `limit` has `"next_from": null`.

### `GET /chats/{chatID}/messages/{sequence}`

Fetch a single message by its position in the log. `404` if it does not exist.

```bash
curl -s $BASE/chats/demo/messages/0
```

### `GET /chats/{chatID}/messages/{sequence}/proof`

Return a **Merkle inclusion proof** for a message. Verify it by recomputing the
root from `entry_hash` and the `proof` path and comparing against `merkle_root`
(which you cross-check against a trusted snapshot). Returns `409 Conflict` until
the covering snapshot is sealed (every 100 messages).

```bash
curl -s $BASE/chats/demo/messages/7/proof
```

```json
{
  "chat_id": "demo",
  "sequence": 7,
  "entry_hash": "…",
  "snapshot_index": 0,
  "merkle_root": "…",
  "proof": [
    {"hash": "…", "is_left": false},
    {"hash": "…", "is_left": true}
  ]
}
```

Verification (pseudocode): start with `running = entry_hash`; for each node,
`running = is_left ? H(node.hash + running) : H(running + node.hash)`; accept if
`running == merkle_root`.

### `GET /chats/{chatID}/messages/{sequence}/verify`

Verify a single message without scanning the whole chat: supported schema
version, intact entry hash, valid Ed25519 signature, and a correct chain link to
its predecessor. `404` if the message does not exist.

```bash
curl -s $BASE/chats/demo/messages/0/verify
# {"sequence":0,"valid":true}
# on failure: {"sequence":0,"valid":false,"reason":"bad signature"}
```

---

### `POST /chats/{chatID}/photos`

Encrypt a photo with the chat's content key, sign the ciphertext locally, and
append it. The server stores **only ciphertext** — it never sees the
content key (or a private key). Plaintext is capped at 10 MiB, `content_type`
must be `image/*`, and unencrypted photos are rejected.

```go
contentKey, _ := crypto.NewContentKey() // shared with chat participants out of band
ciphertext, _ := crypto.Encrypt(contentKey, photoBytes)

msg := models.NewMessage("demo", "alice", pub, ciphertext, "image/jpeg", "cat.jpg", true)
msg = crypto.SignMessage(msg, priv)

body, _ := json.Marshal(msg)
http.Post(BASE+"/chats/demo/photos", "application/json", bytes.NewReader(body))
```

Response `201 Created` — a log entry whose `message.encrypted` is `true` and
`message.content` is the ciphertext. To read the photo back, a client fetches
the message and decrypts `content` with the same `content_key` (AES-256-GCM,
nonce prepended). The server cannot do this for you by design.

### `POST /chats/{chatID}/videos`

Identical to `/photos` — encrypt, sign, and append — but for video
attachments, with `content_type` set to the video's MIME type (e.g.
`video/mp4`). Plaintext is capped at 50 MiB.

---

### `GET /chats/{chatID}/ws`

Upgrades to a WebSocket and pushes a small JSON event for every new entry or
sealed snapshot in `chatID`, so clients don't have to poll `GET
/chats/{chatID}/messages`. Events are a notification only — fetch the actual
message via the REST endpoints above.

```json
{"kind":"entry_appended","chat_id":"demo","sequence":3,"entry_hash":"…"}
```

The server pings the connection periodically to keep it alive through
proxies; clients don't need to send anything.

The handshake accepts any `Origin` — there's no auth/session model this would
protect, and a browser frontend served from a different origin/port than the
API (e.g. a local dev server) needs to be able to open this connection.

---

### `GET /chats/{chatID}/verify`

Walk the entire log: check the hash chain, recompute every entry hash, and
verify every signature. This is the server's own opinion, useful for
monitoring; a client that does not trust the server should repeat the check on
the entries it downloads, as the web client does.

```bash
curl -s $BASE/chats/demo/verify
# {"valid":true,"entries":3}
# on failure: {"valid":false,"entries":3,"reason":"broken chain at seq 2"}
```

### `GET /chats/{chatID}/sync`

Catch-up bundle for a new participant: the latest sealed snapshot (if any) plus
every entry recorded after it, and the current tip hash.

```bash
curl -s $BASE/chats/demo/sync
```

```json
{
  "snapshot": { "chat_id": "demo", "snapshot_index": 0, "merkle_root": "…", "…": "…" },
  "new_entries": [ /* entries after the snapshot */ ],
  "current_hash": "…"
}
```

If the tail is too large for one response, `next_from` is set and the rest is
available from `GET /chats/{chatID}/messages?from=<next_from>`.

## Error responses

Errors are returned as `{"error": "message"}` with an appropriate status code:

| Status | Meaning |
|--------|---------|
| `400 Bad Request` | Malformed body or query parameter |
| `404 Not Found` | Message does not exist |
| `409 Conflict` | The message is already in the log, it refers to an entry the node does not have, no snapshot covers it yet, or this node is a mirror whose origin has rewritten the chat |
| `413 Content Too Large` | The text, photo, video or request body exceeds its limit |
| `422 Unprocessable Entity` | Invalid signature, unsupported schema version, malformed metadata, wrong content type |
| `429 Too Many Requests` | Client IP exceeded its rate limit; see `Retry-After` |
| `500 Internal Server Error` | Unexpected server failure |
| `503 Service Unavailable` | This node is a mirror and cannot reach its origin to store the message |

## Mirrors

A mirror (`MIRROR_OF`) serves the same API. Reads come from its own copy, which is
compared with the origin at most once a second. New messages are forwarded, so the
answers to `POST` requests are those of the origin.

## Rate limiting

Every endpoint except `/healthz` is throttled per client IP with a token
bucket (default `5` requests/second, burst `20`, configurable via the node's
`-rate-limit-rps`/`-rate-limit-burst` flags). Exceeding it returns `429` with
a `Retry-After` header; back off and retry.

The limit applies to the address of the TCP peer. Behind a reverse proxy, set
`TRUSTED_PROXIES` so that the node uses `X-Forwarded-For` instead; the header is
ignored when it comes from anyone else.

## Schema version

Every message carries a `schema_version` that is **bound into the signature**.
A node only accepts and verifies versions it understands (`1` and `2`);
messages with an unknown version are rejected with `422`. Version 2 adds `seen`
to the signed payload as `seen_sequence` and `seen_hash`, both empty strings when
the author had read nothing. Because the version is
part of the signed canonical payload, a future format change bumps the version
without ever making an old message's signature ambiguous or invalid.

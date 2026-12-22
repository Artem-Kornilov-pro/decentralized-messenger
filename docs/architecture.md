# Architecture

## Layers

The core (`models`, `crypto`, `merkle`, `chatlog`) knows nothing about databases
or HTTP. Infrastructure sits behind three interfaces, each with an in-memory
implementation for development and tests:

| Interface | In memory | Production |
|-----------|-----------|------------|
| `storage.Storage` | `InMemoryStorage` | ScyllaDB |
| `cache.Cache` | `InMemory` | Redis |
| `broker.Broker` | `InMemory` | RabbitMQ |

## The log

Each chat is an append-only log. An entry's hash covers its position, the
previous hash and the signed message:

```
message_digest = SHA-256(signing_payload || signature)
entry_hash     = SHA-256("<sequence>:<prev_hash>:<message_digest>")
```

The first entry uses 64 zeros as `prev_hash`. The signing payload is JSON with
sorted keys and includes the schema version, message ID, chat ID, sender, public
key, content, content type, filename, encryption flag, timestamp and, since
schema version 2, the last entry the author had read. Changing any of them
breaks the signature.

```
entry 0 ──► entry 1 ──► … ──► entry 99 ──► entry 100 ──► …
└──────── snapshot 0 ─────────────────┘   └── snapshot 1 …
             Merkle root
```

Every 100 entries are sealed in a snapshot with the Merkle root of their hashes.
A single message can then be proved to belong to the snapshot with about seven
hashes instead of the whole range.

## Detecting omission

A hash chain shows that entries fit together, not that all of them are there:
whoever controls the database can drop a message and recompute every hash after
it. Two mechanisms make this visible.

**References signed by authors.** Every message names the last entry its author
had read (`seen`: sequence and hash). The hash of an entry depends on everything
before it, so the reference vouches for that whole part of the log. To hide a
message, the server would also have to drop every later message by anyone who
had read it.

```
#0 ◄── #1 ◄── #2 ◄── #3          hash chain, computed by the server
        ▲             │
        └── seen ─────┘          signed by the author of #3
```

A node refuses a message that refers to an entry it does not have. The browser
checks references whenever both entries are loaded, and all of them during
**Verify whole chat**.

**A checkpoint in the browser.** The browser stores the position and hash of the
last entry it has read. Each time it opens a chat or reconnects, it asks the node
for the hash at that position. If the entry is gone or different, the chat is
paused with a warning until the user decides to continue. This also happens when
an in-memory node restarts.

## Sending a message

```mermaid
sequenceDiagram
  participant A as Sender's browser
  participant N as Node
  participant S as ScyllaDB
  participant Q as RabbitMQ
  participant B as Reader's browser
  A->>A: encrypt, sign
  A->>N: POST message
  N->>N: check signature and limits
  N->>S: read the last entry
  N->>S: INSERT IF NOT EXISTS
  N->>Q: publish event
  N-->>A: 201, log entry
  Q-->>N: event, on every node
  N-->>B: WebSocket notification
  B->>N: fetch new entries
  B->>B: verify, decrypt
```

WebSocket events only say that something changed. The browser always fetches the
entry over HTTP and verifies it before display.

## Several nodes

Nodes can serve the same chat over one ScyllaDB cluster. An append is a
lightweight transaction on `(chat_id, sequence)`: one node wins a position, the
others read the new tip and retry, so the chain never forks. RabbitMQ carries
events between nodes, so a reader connected to one node sees messages sent
through another.

## Large content

ScyllaDB rejects writes above 16 MiB, so content over 256 KiB is stored in 1 MiB
chunks in `content_chunks`, addressed by its SHA-256. Chunks are written before
the entry that refers to them, so an interrupted upload never leaves a broken
message in the log.

## Failures

| Failure | Behaviour |
|---------|-----------|
| ScyllaDB or RabbitMQ is not ready at startup | The node keeps trying for two minutes, then exits |
| RabbitMQ goes away | Messages are still stored, and events still reach clients of the same node. The node reconnects by itself. Events for other nodes are lost in the meantime, but their clients see the messages on the next fetch |
| Saving a snapshot fails | The message is unaffected; the range is sealed on the next proof request or at the next boundary |
| A response is lost and the client retries | The message ID is already in the log, so the node answers `409` instead of storing it twice |
| The browser loses its connection | It reconnects and fetches what it missed |
| The node receives `SIGTERM` | It finishes requests in progress for up to 15 seconds |

## Catching up from a snapshot

`GET /chats/{chatID}/sync` returns the latest snapshot and the entries after it.
A client can check that the first of those entries continues from the snapshot's
`last_entry_hash` without downloading older history. It then relies on the
snapshot for everything before that point, so the web client does not use this
shortcut: **Verify whole chat** walks the log from the first entry.

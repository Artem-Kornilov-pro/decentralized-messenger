import { describe, expect, it } from 'vitest'
import type { LogEntry, ProofNode } from '../api/types'
import { bytesToBase64 } from './base64'
import { computeEntryHash, verifyEntry, verifyMerkleProof } from './verify'
import vectorsJSON from './testdata/interop.json?raw'

// Produced by the Go implementation: internal/chatlog/interop_test.go.
const vectors: {
  entries: LogEntry[]
  merkle: { leaves: string[]; root: string; proofs: ProofNode[][] }
} = JSON.parse(vectorsJSON)
const { entries, merkle } = vectors
const chatId = entries[0].message.chat_id

function forge(entry: LogEntry, message: Partial<LogEntry['message']>): LogEntry {
  return { ...entry, message: { ...entry.message, ...message } }
}

/** What a dishonest server would do: alter a message and fix up the hash. */
async function rehash(entry: LogEntry): Promise<LogEntry> {
  return { ...entry, entry_hash: await computeEntryHash(entry) }
}

describe('verifyEntry', () => {
  it('accepts every entry the server implementation produces', async () => {
    for (const [i, entry] of entries.entries()) {
      const prev = i > 0 ? entries[i - 1].entry_hash : null
      expect(await verifyEntry(chatId, entry, prev)).toBeNull()
    }
  })

  it('skips the chain link when the previous entry is unknown', async () => {
    expect(await verifyEntry(chatId, entries[2], null)).toBeNull()
  })

  it('detects altered content', async () => {
    expect(await verifyEntry(chatId, forge(entries[0], { content: btoa('bye') }), null)).toBe('hash')
  })

  it('detects altered content even when the entry hash was recomputed', async () => {
    const forged = await rehash(forge(entries[0], { content: btoa('bye') }))
    expect(await verifyEntry(chatId, forged, null)).toBe('signature')
  })

  it('detects a message attributed to another key', async () => {
    const forged = await rehash(forge(entries[0], { public_key: bytesToBase64(new Uint8Array(32)) }))
    expect(await verifyEntry(chatId, forged, null)).toBe('signature')
  })

  it('detects a removed or reordered predecessor', async () => {
    expect(await verifyEntry(chatId, entries[2], entries[0].entry_hash)).toBe('chain')
    expect(await verifyEntry(chatId, await rehash({ ...entries[1], sequence: 0 }), null)).toBe('chain')
  })

  it('detects a message signed for another chat', async () => {
    expect(await verifyEntry('other', entries[0], null)).toBe('chat')
  })

  it('rejects unknown schema versions and malformed fields', async () => {
    expect(await verifyEntry(chatId, forge(entries[0], { schema_version: 2 }), null)).toBe('schema')
    expect(await verifyEntry(chatId, forge(entries[0], { signature: '%%%' }), null)).toBe('signature')
  })
})

describe('verifyMerkleProof', () => {
  it('accepts the proofs the server implementation produces', async () => {
    for (const [i, leaf] of merkle.leaves.entries()) {
      expect(await verifyMerkleProof(leaf, merkle.proofs[i], merkle.root)).toBe(true)
    }
  })

  it('rejects a proof for another entry', async () => {
    expect(await verifyMerkleProof(merkle.leaves[1], merkle.proofs[0], merkle.root)).toBe(false)
  })
})

import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fetchHistory } from '../api/client'
import type { LogEntry } from '../api/types'
import { computeEntryHash } from '../crypto/verify'
import vectorsJSON from '../crypto/testdata/interop.json?raw'
import { verifyChat } from './verifyChat'

vi.mock('../api/client', () => ({ fetchHistory: vi.fn() }))

const { entries }: { entries: LogEntry[] } = JSON.parse(vectorsJSON)
const chatId = entries[0].message.chat_id

/** Serves `log` in pages of two, like a node would. */
function serve(log: LogEntry[]) {
  vi.mocked(fetchHistory).mockImplementation(async (_chatId, from) => {
    const messages = log.filter((e) => e.sequence >= from).slice(0, 2)
    return { messages, next_from: messages.length === 2 ? messages[1].sequence + 1 : null }
  })
}

beforeEach(() => {
  vi.mocked(fetchHistory).mockReset()
})

describe('verifyChat', () => {
  it('accepts an intact log across pages', async () => {
    serve(entries)
    expect(await verifyChat(chatId, null)).toEqual({ valid: true, entries: 5 })
  })

  it('accepts an empty chat', async () => {
    serve([])
    expect(await verifyChat(chatId, null)).toEqual({ valid: true, entries: 0 })
  })

  it('detects a message removed from the middle', async () => {
    serve([entries[0], entries[2]])
    expect(await verifyChat(chatId, null)).toEqual({ valid: false, sequence: 2, failure: 'chain' })
  })

  it('detects an altered message', async () => {
    const forged = { ...entries[1], message: { ...entries[1].message, sender_id: 'mallory' } }
    serve([entries[0], forged, entries[2]])
    expect(await verifyChat(chatId, null)).toEqual({ valid: false, sequence: 1, failure: 'hash' })
  })
  it('detects a dropped message even when every later hash was recomputed', async () => {
    const log = [entries[0], entries[1]]
    for (const entry of entries.slice(3)) {
      const moved = { ...entry, sequence: log.length, prev_hash: log[log.length - 1].entry_hash }
      log.push({ ...moved, entry_hash: await computeEntryHash(moved) })
    }
    serve(log)
    expect(await verifyChat(chatId, null)).toEqual({ valid: false, sequence: 3, failure: 'history' })
  })

  it('compares the log with what this browser has read', async () => {
    serve(entries.slice(0, 2))
    expect(await verifyChat(chatId, entries[1])).toEqual({ valid: true, entries: 2 })
    expect(await verifyChat(chatId, entries[2])).toEqual({ valid: false, sequence: 2, failure: 'missing' })
    const other = { sequence: 1, entry_hash: entries[0].entry_hash }
    expect(await verifyChat(chatId, other)).toEqual({ valid: false, sequence: 1, failure: 'rewritten' })
  })
})

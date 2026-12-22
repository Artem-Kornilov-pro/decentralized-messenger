import { fetchHistory } from '../api/client'
import type { EntryRef } from '../api/types'
import { GENESIS_HASH, verifyEntry, type VerifyFailure } from '../crypto/verify'
import type { HistoryProblem } from './HistoryAlert'

export type ChatVerification =
  | { valid: true; entries: number }
  | { valid: false; sequence: number; failure: VerifyFailure | HistoryProblem }

const PAGE_SIZE = 200

/** Downloads the whole log and checks it locally: every signature, every entry
 * hash, that each entry follows the previous one without gaps, and that nothing
 * the authors or this browser (`lastRead`) had seen is gone. */
export async function verifyChat(
  chatId: string,
  lastRead: EntryRef | null,
): Promise<ChatVerification> {
  const hashes: string[] = []
  let from: number | null = 0
  while (from !== null) {
    const page = await fetchHistory(chatId, from, PAGE_SIZE)
    for (const entry of page.messages) {
      const failure =
        entry.sequence === hashes.length
          ? await verifyEntry(
              chatId,
              entry,
              hashes.at(-1) ?? GENESIS_HASH,
              hashes[entry.message.seen?.sequence ?? -1] ?? null,
            )
          : 'chain'
      if (failure) return { valid: false, sequence: entry.sequence, failure }
      hashes.push(entry.entry_hash)
    }
    from = page.next_from
  }
  if (lastRead && hashes[lastRead.sequence] !== lastRead.entry_hash) {
    const failure = lastRead.sequence < hashes.length ? 'rewritten' : 'missing'
    return { valid: false, sequence: lastRead.sequence, failure }
  }
  return { valid: true, entries: hashes.length }
}

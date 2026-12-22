import { fetchHistory } from '../api/client'
import { GENESIS_HASH, verifyEntry, type VerifyFailure } from '../crypto/verify'

export type ChatVerification =
  | { valid: true; entries: number }
  | { valid: false; sequence: number; failure: VerifyFailure }

const PAGE_SIZE = 200

/** Downloads the whole log and checks it locally: every signature, every entry
 * hash, and that each entry follows the previous one without gaps. */
export async function verifyChat(chatId: string): Promise<ChatVerification> {
  let expected = 0
  let prevHash = GENESIS_HASH
  let from: number | null = 0
  while (from !== null) {
    const page = await fetchHistory(chatId, from, PAGE_SIZE)
    for (const entry of page.messages) {
      const failure =
        entry.sequence === expected ? await verifyEntry(chatId, entry, prevHash) : 'chain'
      if (failure) return { valid: false, sequence: entry.sequence, failure }
      prevHash = entry.entry_hash
      expected++
    }
    from = page.next_from
  }
  return { valid: true, entries: expected }
}

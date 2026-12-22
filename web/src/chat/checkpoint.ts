// Remembers, per chat, the last entry this browser has read. Its hash covers
// all of the history before it, so on the next visit a server that removed or
// rewrote anything the user has already seen gives itself away.
import type { EntryRef } from '../api/types'

const storageKey = (chatId: string) => `messenger.lastRead.${chatId}`

export function loadCheckpoint(chatId: string): EntryRef | null {
  try {
    const parsed: unknown = JSON.parse(localStorage.getItem(storageKey(chatId)) ?? 'null')
    if (
      parsed !== null &&
      typeof parsed === 'object' &&
      'sequence' in parsed &&
      Number.isSafeInteger(parsed.sequence) &&
      'entry_hash' in parsed &&
      typeof parsed.entry_hash === 'string'
    ) {
      return { sequence: Number(parsed.sequence), entry_hash: parsed.entry_hash }
    }
  } catch {
    // Unreadable value or no storage at all: start without a checkpoint.
  }
  return null
}

export function saveCheckpoint(chatId: string, entry: EntryRef | null): void {
  try {
    if (entry) {
      const { sequence, entry_hash } = entry
      localStorage.setItem(storageKey(chatId), JSON.stringify({ sequence, entry_hash }))
    } else {
      localStorage.removeItem(storageKey(chatId))
    }
  } catch {
    // Storage is full or unavailable; the chat still works without it.
  }
}

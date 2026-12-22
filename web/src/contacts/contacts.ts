// Names are free to choose, so a name alone proves nothing. This browser keeps
// track of which key used which name first, and warns when a different key turns
// up under the same name. Keys the user has compared in person can be trusted.
import type { LogEntry } from '../api/types'

export interface Contact {
  /** The name this key used when it was first seen. */
  name: string
  trusted: boolean
}

/** Contacts by public key (base64), in the order they were first seen. */
export type Contacts = Record<string, Contact>

/** What is known about the author of a message:
 * - self: the user's own key
 * - trusted: a key the user has confirmed, under its usual name
 * - known: no contradiction, but not confirmed either
 * - impostor: the name belongs to somebody else */
export type SenderStatus = 'self' | 'trusted' | 'known' | 'impostor'

const STORAGE_KEY = 'messenger.contacts'

export function parseContacts(value: unknown): Contacts {
  if (value === null || typeof value !== 'object' || Array.isArray(value)) return {}
  return Object.fromEntries(
    Object.entries(value).filter(
      ([, c]) => typeof c?.name === 'string' && typeof c?.trusted === 'boolean',
    ),
  )
}

export function loadContacts(): Contacts {
  try {
    return parseContacts(JSON.parse(localStorage.getItem(STORAGE_KEY) ?? 'null'))
  } catch {
    return {}
  }
}

export function saveContacts(contacts: Contacts): void {
  localStorage.setItem(STORAGE_KEY, JSON.stringify(contacts))
}

// Cyrillic letters that look like Latin ones, after lowercasing.
const LOOKALIKES: Record<string, string> = {
  а: 'a', в: 'b', е: 'e', ё: 'e', і: 'i', ј: 'j', к: 'k', м: 'm',
  н: 'h', о: 'o', р: 'p', с: 'c', ѕ: 's', т: 't', у: 'y', х: 'x',
}

/** Reduces a name to what a reader perceives, so that "Alice", "alice " and an
 * "alice" spelled with a Cyrillic "а" count as the same name. */
export function nameSkeleton(name: string): string {
  return name
    .normalize('NFKC')
    .replace(/\p{Cf}/gu, '') // zero-width and direction characters
    .toLowerCase()
    .replace(/\s+/gu, ' ')
    .trim()
    .replace(/./gu, (char) => LOOKALIKES[char] ?? char)
}

/** Adds the authors of the given messages who are not known yet. Returns the
 * same object if there is nobody new. */
export function rememberSenders(contacts: Contacts, messages: LogEntry[], ownKey: string): Contacts {
  let next = contacts
  for (const { message } of messages) {
    if (message.public_key === ownKey || Object.hasOwn(next, message.public_key)) continue
    next = { ...next, [message.public_key]: { name: message.sender_id, trusted: false } }
  }
  return next
}

export function senderStatus(
  contacts: Contacts,
  own: { key: string; name: string },
  key: string,
  name: string,
): SenderStatus {
  if (key === own.key) return 'self'
  const skeleton = nameSkeleton(name)
  const contact = contacts[key]
  if (contact?.trusted && nameSkeleton(contact.name) === skeleton) return 'trusted'
  if (nameSkeleton(own.name) === skeleton) return 'impostor'

  const holders = Object.entries(contacts).filter(([, c]) => nameSkeleton(c.name) === skeleton)
  const owner = holders.find(([, c]) => c.trusted) ?? holders[0]
  return owner && owner[0] !== key ? 'impostor' : 'known'
}

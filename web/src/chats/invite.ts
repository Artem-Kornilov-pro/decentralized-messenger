// Invitation links look like https://host/#chat=<id>&key=<base64url>. Browsers
// never send the part after "#" to the server, so the key stays between the
// people who have the link.
import { base64ToBytes, bytesToBase64 } from '../crypto/base64'
import { CONTENT_KEY_SIZE } from '../crypto/aesgcm'

export interface Invite {
  chatId: string
  /** The chat's encryption key, or null if the chat is not encrypted. */
  key: Uint8Array | null
}

const MAX_CHAT_ID_BYTES = 200 // models.MaxChatIDBytes

export function buildInviteLink(baseUrl: string, { chatId, key }: Invite): string {
  const params = new URLSearchParams({ chat: chatId })
  if (key) {
    params.set('key', bytesToBase64(key).replaceAll('+', '-').replaceAll('/', '_').replace(/=+$/, ''))
  }
  return `${baseUrl}#${params}`
}

/** Reads an invitation from a URL fragment. Returns null if the fragment is not
 * one, and 'damaged' if it is but cannot be used, e.g. because it was cut off. */
export function parseInvite(fragment: string): Invite | 'damaged' | null {
  const params = new URLSearchParams(fragment.replace(/^#/, ''))
  const chatId = params.get('chat')
  if (chatId === null) return null
  if (!chatId.trim() || new TextEncoder().encode(chatId).length > MAX_CHAT_ID_BYTES) return 'damaged'

  const encoded = params.get('key')
  if (encoded === null) return { chatId, key: null }
  try {
    const key = base64ToBytes(encoded.replaceAll('-', '+').replaceAll('_', '/'))
    return key.length === CONTENT_KEY_SIZE ? { chatId, key } : 'damaged'
  } catch {
    return 'damaged'
  }
}

/** Reads the invitation this page was opened with and removes it from the
 * address bar, so that the key does not linger in the browser history. */
export function takeInvite(): Invite | 'damaged' | null {
  const invite = parseInvite(window.location.hash)
  if (invite) {
    window.history.replaceState(null, '', window.location.pathname + window.location.search)
  }
  return invite
}

/** Makes an ID nobody can guess: knowing the ID is enough to open a chat. */
export function newPrivateChatId(name: string): string {
  const random = crypto.getRandomValues(new Uint8Array(8))
  const suffix = Array.from(random, (b) => b.toString(16).padStart(2, '0')).join('')
  return `${name.trim() || 'chat'}-${suffix}`
}

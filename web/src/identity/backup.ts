// A backup file holds everything needed to continue on another device: the
// identity, the joined chats with their keys, and the contacts. It is encrypted
// with a key derived from a passphrase.
import { CONTENT_KEY_SIZE, decrypt, encrypt } from '../crypto/aesgcm'
import { base64ToBytes, bytesToBase64, utf8ToBytes } from '../crypto/base64'
import { parseContacts, type Contacts } from '../contacts/contacts'
import type { Identity } from './types'

export interface BackupContents {
  identity: Identity
  chats: { id: string; key: Uint8Array | null }[]
  contacts: Contacts
}

export const MIN_PASSPHRASE_LENGTH = 8

const FORMAT = 'decentralized-messenger-backup'
const VERSION = 1
const ITERATIONS = 600_000
const MAX_ITERATIONS = 10_000_000 // a crafted file must not freeze the page

export class BackupError extends Error {
  /** What went wrong: not a backup file, or a wrong passphrase. */
  reason: 'format' | 'passphrase'

  constructor(reason: 'format' | 'passphrase') {
    super(`backup: bad ${reason}`)
    this.reason = reason
  }
}

async function deriveKey(passphrase: string, salt: Uint8Array, iterations: number) {
  const material = await crypto.subtle.importKey(
    'raw',
    utf8ToBytes(passphrase.normalize('NFKC')) as BufferSource,
    'PBKDF2',
    false,
    ['deriveBits'],
  )
  const bits = await crypto.subtle.deriveBits(
    { name: 'PBKDF2', hash: 'SHA-256', salt: salt as BufferSource, iterations },
    material,
    CONTENT_KEY_SIZE * 8,
  )
  return new Uint8Array(bits)
}

export async function createBackup(contents: BackupContents, passphrase: string): Promise<string> {
  const { identity, chats, contacts } = contents
  const plaintext = JSON.stringify({
    identity: {
      senderId: identity.senderId,
      publicKey: bytesToBase64(identity.publicKey),
      secretKey: bytesToBase64(identity.secretKey),
    },
    chats: chats.map(({ id, key }) => ({ id, key: key && bytesToBase64(key) })),
    contacts,
  })
  const salt = crypto.getRandomValues(new Uint8Array(16))
  const data = await encrypt(await deriveKey(passphrase, salt, ITERATIONS), utf8ToBytes(plaintext))
  return JSON.stringify({
    format: FORMAT,
    version: VERSION,
    iterations: ITERATIONS,
    salt: bytesToBase64(salt),
    data: bytesToBase64(data),
  })
}

function bytesOfLength(encoded: unknown, length: number): Uint8Array {
  const bytes = base64ToBytes(String(encoded))
  if (bytes.length !== length) throw new Error('unexpected length')
  return bytes
}

/** Decrypts a backup file. Throws a BackupError if that is not possible. */
export async function openBackup(file: string, passphrase: string): Promise<BackupContents> {
  let salt: Uint8Array, data: Uint8Array, iterations: number
  try {
    const parsed = JSON.parse(file)
    iterations = parsed.iterations
    if (
      parsed.format !== FORMAT ||
      parsed.version !== VERSION ||
      !Number.isInteger(iterations) ||
      iterations < 1 ||
      iterations > MAX_ITERATIONS
    ) {
      throw new Error('not a backup')
    }
    salt = base64ToBytes(parsed.salt)
    data = base64ToBytes(parsed.data)
  } catch {
    throw new BackupError('format')
  }

  let plaintext: Uint8Array
  try {
    plaintext = await decrypt(await deriveKey(passphrase, salt, iterations), data)
  } catch {
    throw new BackupError('passphrase')
  }

  try {
    const { identity, chats, contacts } = JSON.parse(new TextDecoder().decode(plaintext))
    return {
      identity: {
        senderId: String(identity.senderId),
        publicKey: bytesOfLength(identity.publicKey, 32),
        secretKey: bytesOfLength(identity.secretKey, 32),
      },
      chats: chats.map((chat: { id: unknown; key: unknown }) => ({
        id: String(chat.id),
        key: chat.key === null ? null : bytesOfLength(chat.key, CONTENT_KEY_SIZE),
      })),
      contacts: parseContacts(contacts),
    }
  } catch {
    throw new BackupError('format')
  }
}

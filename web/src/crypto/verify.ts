// Client-side verification of the log. The server is not trusted: everything
// it returns is checked here against the sender's signature and the hash chain,
// mirroring internal/models/message.go and internal/merkle/tree.go.
import type { LogEntry, ProofNode } from '../api/types'
import { base64ToBytes, utf8ToBytes } from './base64'
import { verify } from './ed25519'
import { SUPPORTED_VERSIONS, wireSigningPayload } from './signedMessage'

/** prev_hash of the first entry in every chat. */
export const GENESIS_HASH = '0'.repeat(64)

/** Why an entry is not trustworthy. */
export type VerifyFailure =
  | 'schema' // signed in a format this client does not know
  | 'chat' // signed for a different chat
  | 'hash' // content does not match the entry hash
  | 'signature' // not signed by the claimed key
  | 'chain' // does not follow the previous entry
  | 'history' // its author had read an entry that is not in this log

async function sha256Hex(data: Uint8Array): Promise<string> {
  const digest = await crypto.subtle.digest('SHA-256', data as BufferSource)
  return Array.from(new Uint8Array(digest), (b) => b.toString(16).padStart(2, '0')).join('')
}

/** Reproduces LogEntry.ComputeHash(). */
export async function computeEntryHash(entry: LogEntry): Promise<string> {
  const payload = wireSigningPayload(entry.message)
  const signature = base64ToBytes(entry.message.signature)
  const signed = new Uint8Array(payload.length + signature.length)
  signed.set(payload, 0)
  signed.set(signature, payload.length)
  const messageDigest = await sha256Hex(signed)
  return sha256Hex(utf8ToBytes(`${entry.sequence}:${entry.prev_hash}:${messageDigest}`))
}

/** Checks one entry of a chat. The hashes of the previous entry and of the one
 * the author had seen are compared as well; pass null for an entry that is not
 * at hand. Returns null if everything checks out. */
export async function verifyEntry(
  chatId: string,
  entry: LogEntry,
  prevHash: string | null,
  seenHash: string | null,
): Promise<VerifyFailure | null> {
  const { message } = entry
  if (!SUPPORTED_VERSIONS.includes(message.schema_version)) return 'schema'
  if (message.chat_id !== chatId) return 'chat'
  try {
    if ((await computeEntryHash(entry)) !== entry.entry_hash) return 'hash'
    const signed = await verify(
      base64ToBytes(message.signature),
      wireSigningPayload(message),
      base64ToBytes(message.public_key),
    )
    if (!signed) return 'signature'
  } catch {
    return 'signature' // malformed key, signature or base64
  }
  const expectedPrev = entry.sequence === 0 ? GENESIS_HASH : prevHash
  if (expectedPrev !== null && entry.prev_hash !== expectedPrev) return 'chain'
  // Version 1 does not sign `seen`, so anyone could have put it there.
  if (message.seen && message.schema_version >= 2) {
    const { sequence, entry_hash } = message.seen
    if (sequence >= entry.sequence) return 'history'
    if (seenHash !== null && entry_hash !== seenHash) return 'history'
  }
  return null
}

/** Recomputes the Merkle root from an entry hash and its inclusion proof. */
export async function verifyMerkleProof(
  entryHash: string,
  proof: ProofNode[],
  root: string,
): Promise<boolean> {
  let running = entryHash
  for (const node of proof) {
    running = await sha256Hex(utf8ToBytes(node.is_left ? node.hash + running : running + node.hash))
  }
  return running === root
}

import type { SignedMessageJSON } from '../crypto/signedMessage'
import type {
  ApiError,
  HashesResponse,
  HistoryResponse,
  InclusionProof,
  LogEntry,
} from './types'

export class ApiRequestError extends Error {
  status: number

  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

const MAX_ATTEMPTS = 4

/** fetch that waits and retries when the node rate-limits this client. A 429 is
 * returned before the request is processed, so repeating a POST is safe. */
async function request(url: string, init?: RequestInit): Promise<Response> {
  for (let attempt = 1; ; attempt++) {
    const resp = await fetch(url, init)
    if (resp.status !== 429 || attempt === MAX_ATTEMPTS) return resp
    const seconds = Number(resp.headers.get('Retry-After')) || 1
    await new Promise((resolve) => setTimeout(resolve, seconds * 1000 * attempt))
  }
}

async function parseOrThrow<T>(resp: Response): Promise<T> {
  if (!resp.ok) {
    let message = resp.statusText
    try {
      const body: ApiError = await resp.json()
      if (body.error) message = body.error
    } catch {
      // body wasn't JSON; fall back to statusText
    }
    throw new ApiRequestError(resp.status, message)
  }
  return resp.json()
}

async function postSignedMessage(
  chatId: string,
  resource: 'messages' | 'photos' | 'videos',
  msg: SignedMessageJSON,
): Promise<LogEntry> {
  const resp = await request(`/chats/${encodeURIComponent(chatId)}/${resource}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(msg),
  })
  return parseOrThrow<LogEntry>(resp)
}

/** POSTs a pre-signed message to /chats/{chatID}/messages. */
export function sendText(chatId: string, msg: SignedMessageJSON): Promise<LogEntry> {
  return postSignedMessage(chatId, 'messages', msg)
}

/** POSTs a pre-signed, encrypted photo to /chats/{chatID}/photos. */
export function sendPhoto(chatId: string, msg: SignedMessageJSON): Promise<LogEntry> {
  return postSignedMessage(chatId, 'photos', msg)
}

/** POSTs a pre-signed, encrypted video to /chats/{chatID}/videos. */
export function sendVideo(chatId: string, msg: SignedMessageJSON): Promise<LogEntry> {
  return postSignedMessage(chatId, 'videos', msg)
}

async function fetchPage(chatId: string, query: Record<string, number>): Promise<HistoryResponse> {
  const params = new URLSearchParams(Object.entries(query).map(([k, v]) => [k, String(v)]))
  return parseOrThrow<HistoryResponse>(
    await request(`/chats/${encodeURIComponent(chatId)}/messages?${params}`),
  )
}

/** Pages forward through a chat's history from sequence `from`. */
export function fetchHistory(chatId: string, from: number, limit = 50): Promise<HistoryResponse> {
  return fetchPage(chatId, { from, limit })
}

/** Fetches the last `count` messages of a chat. */
export function fetchTail(chatId: string, count = 50): Promise<HistoryResponse> {
  return fetchPage(chatId, { tail: count })
}

/** Returns the hash of one entry, or null if the server has no such entry. */
export async function fetchEntryHash(chatId: string, sequence: number): Promise<string | null> {
  const resp = await request(
    `/chats/${encodeURIComponent(chatId)}/hashes?from=${sequence}&limit=1`,
  )
  const { hashes } = await parseOrThrow<HashesResponse>(resp)
  return hashes[0] ?? null
}

/** Fetches a Merkle inclusion proof for a message; 409 until its snapshot seals. */
export async function fetchProof(chatId: string, sequence: number): Promise<InclusionProof> {
  const resp = await request(`/chats/${encodeURIComponent(chatId)}/messages/${sequence}/proof`)
  return parseOrThrow<InclusionProof>(resp)
}

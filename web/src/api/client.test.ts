import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  ApiRequestError,
  fetchHistory,
  fetchProof,
  fetchTail,
  sendPhoto,
  sendText,
  sendVideo,
} from './client'
import type { SignedMessageJSON } from '../crypto/signedMessage'

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

describe('api client', () => {
  beforeEach(() => {
    vi.stubGlobal('fetch', vi.fn())
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('POSTs a signed message to /chats/{chatID}/messages', async () => {
    const entry = { sequence: 0, message: {}, prev_hash: '', entry_hash: 'abc' }
    vi.mocked(fetch).mockResolvedValueOnce(jsonResponse(entry, 201))

    const msg = { chat_id: 'demo' } as unknown as SignedMessageJSON
    const got = await sendText('demo', msg)

    expect(got.entry_hash).toBe('abc')
    const [url, init] = vi.mocked(fetch).mock.calls[0]
    expect(url).toBe('/chats/demo/messages')
    expect(init?.method).toBe('POST')
    expect(JSON.parse(init?.body as string)).toEqual(msg)
  })

  it('POSTs a signed photo to /chats/{chatID}/photos', async () => {
    const entry = { sequence: 1, message: {}, prev_hash: '', entry_hash: 'photo-hash' }
    vi.mocked(fetch).mockResolvedValueOnce(jsonResponse(entry, 201))

    const msg = { chat_id: 'demo' } as unknown as SignedMessageJSON
    const got = await sendPhoto('demo', msg)

    expect(got.entry_hash).toBe('photo-hash')
    const [url] = vi.mocked(fetch).mock.calls[0]
    expect(url).toBe('/chats/demo/photos')
  })

  it('POSTs a signed video to /chats/{chatID}/videos', async () => {
    const entry = { sequence: 2, message: {}, prev_hash: '', entry_hash: 'video-hash' }
    vi.mocked(fetch).mockResolvedValueOnce(jsonResponse(entry, 201))

    const msg = { chat_id: 'demo' } as unknown as SignedMessageJSON
    const got = await sendVideo('demo', msg)

    expect(got.entry_hash).toBe('video-hash')
    const [url] = vi.mocked(fetch).mock.calls[0]
    expect(url).toBe('/chats/demo/videos')
  })

  it('fetches a history page with from/limit query params', async () => {
    const page = { messages: [], next_from: null }
    vi.mocked(fetch).mockResolvedValueOnce(jsonResponse(page))

    await fetchHistory('demo', 5, 10)

    const [url] = vi.mocked(fetch).mock.calls[0]
    expect(url).toBe('/chats/demo/messages?from=5&limit=10')
  })

  it('fetches the end of a chat with the tail query param', async () => {
    vi.mocked(fetch).mockResolvedValueOnce(jsonResponse({ messages: [], next_from: null }))
    await fetchTail('a b', 20)
    expect(vi.mocked(fetch).mock.calls[0][0]).toBe('/chats/a%20b/messages?tail=20')
  })

  it('waits and retries when the node rate-limits the client', async () => {
    vi.useFakeTimers()
    try {
      vi.mocked(fetch)
        .mockResolvedValueOnce(jsonResponse({ error: 'rate limit exceeded' }, 429))
        .mockResolvedValueOnce(jsonResponse({ messages: [], next_from: null }))
      const page = fetchHistory('demo', 0)
      await vi.runAllTimersAsync()
      expect((await page).messages).toEqual([])
      expect(fetch).toHaveBeenCalledTimes(2)
    } finally {
      vi.useRealTimers()
    }
  })

  it('gives up after repeated rate limiting', async () => {
    vi.useFakeTimers()
    try {
      vi.mocked(fetch).mockImplementation(() =>
        Promise.resolve(jsonResponse({ error: 'rate limit exceeded' }, 429)),
      )
      const page = expect(fetchHistory('demo', 0)).rejects.toMatchObject({ status: 429 })
      await vi.runAllTimersAsync()
      await page
    } finally {
      vi.useRealTimers()
    }
  })

  it('fetches a Merkle inclusion proof', async () => {
    const proof = {
      chat_id: 'demo',
      sequence: 7,
      entry_hash: 'abc',
      snapshot_index: 0,
      merkle_root: 'root',
      proof: [{ hash: 'sib', is_left: true }],
    }
    vi.mocked(fetch).mockResolvedValueOnce(jsonResponse(proof))

    const got = await fetchProof('demo', 7)

    expect(got).toEqual(proof)
    const [url] = vi.mocked(fetch).mock.calls[0]
    expect(url).toBe('/chats/demo/messages/7/proof')
  })

  it('throws ApiRequestError with the server error message on failure', async () => {
    vi.mocked(fetch).mockResolvedValueOnce(jsonResponse({ error: 'bad signature' }, 422))

    await expect(sendText('demo', {} as SignedMessageJSON)).rejects.toMatchObject(
      new ApiRequestError(422, 'bad signature'),
    )
  })
})

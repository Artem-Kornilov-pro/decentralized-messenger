// @vitest-environment jsdom
import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useChat } from './useChat'
import {
  ApiRequestError,
  fetchEntryHash,
  fetchHistory,
  fetchTail,
  sendPhoto,
  sendText,
  sendVideo,
} from '../api/client'
import { openStream, type StreamHandlers } from '../api/stream'
import { sign } from '../crypto/ed25519'
import { encrypt } from '../crypto/aesgcm'
import type { Identity } from '../identity/types'
import type { LogEntry } from '../api/types'
import { loadCheckpoint, saveCheckpoint } from './checkpoint'

vi.mock('../api/client', async (importOriginal) => ({
  ApiRequestError: (await importOriginal<typeof import('../api/client')>()).ApiRequestError,
  fetchEntryHash: vi.fn(),
  fetchHistory: vi.fn(),
  fetchTail: vi.fn(),
  sendText: vi.fn(),
  sendPhoto: vi.fn(),
  sendVideo: vi.fn(),
}))
vi.mock('../api/stream', () => ({
  openStream: vi.fn(),
}))
// useChat's send()/sendAttachment() sign/encrypt via the real ed25519/aesgcm
// modules, which use crypto.subtle internally. jsdom's crypto.subtle runs
// typed arrays in a different realm than @noble/ed25519 expects (see
// crypto/ed25519.ts's test file for the same issue), so both are mocked
// here — correctness is already covered by ed25519.test.ts, aesgcm.test.ts,
// and signedMessage.test.ts; this file only cares about useChat's own
// orchestration. Re-applied in beforeEach since resetAllMocks (afterEach)
// would otherwise wipe these implementations too.
vi.mock('../crypto/ed25519', () => ({
  sign: vi.fn(),
}))
vi.mock('../crypto/aesgcm', () => ({
  encrypt: vi.fn(),
}))

const identity: Identity = {
  senderId: 'alice',
  publicKey: new Uint8Array(32).fill(1),
  secretKey: new Uint8Array(32).fill(2),
}

function entry(sequence: number): LogEntry {
  return {
    sequence,
    message: {
      schema_version: 1,
      message_id: `id-${sequence}`,
      chat_id: 'c1',
      sender_id: 'alice',
      content: btoa(`msg-${sequence}`),
      content_type: 'text/plain',
      encrypted: false,
      timestamp: '2026-01-01T00:00:00Z',
      public_key: 'cHVi',
      signature: 'c2ln',
    },
    prev_hash: '',
    entry_hash: `hash-${sequence}`,
  }
}

let stream: StreamHandlers
let closeStream: () => void

beforeEach(() => {
  localStorage.clear()
  vi.mocked(fetchEntryHash).mockImplementation(async (_chatId, sequence) => `hash-${sequence}`)
  closeStream = vi.fn<() => void>()
  vi.mocked(sign).mockResolvedValue(new Uint8Array([9, 9, 9]))
  vi.mocked(encrypt).mockImplementation((_key, plaintext) =>
    Promise.resolve(new Uint8Array([...new Uint8Array(12), ...plaintext])),
  )

  vi.mocked(openStream).mockImplementation((_chatId, handlers) => {
    stream = handlers
    return closeStream
  })
})

afterEach(() => {
  vi.resetAllMocks()
})

const contentKey = new Uint8Array(32).fill(4)

function page(sequences: number[], next_from: number | null = null) {
  return { messages: sequences.map(entry), next_from }
}

/** Renders the hook on a chat whose last page is `tail` and waits for it. */
async function loadedHook(tail: number[] = [], key: Uint8Array | null = null) {
  vi.mocked(fetchTail).mockResolvedValueOnce(page(tail))
  const { result } = renderHook(() => useChat('c1', identity, key))
  await waitFor(() => expect(result.current.loaded).toBe(true))
  return result
}

const sequences = (result: { current: ReturnType<typeof useChat> }) =>
  result.current.messages.map((e) => e.sequence)

function announce(sequence: number, chat_id = 'c1') {
  return act(async () => {
    stream.onEvent({ kind: 'entry_appended', chat_id, sequence, entry_hash: 'h' })
  })
}

describe('useChat', () => {
  it('loads the end of the chat first', async () => {
    const result = await loadedHook([7, 8])
    expect(sequences(result)).toEqual([7, 8])
    expect(result.current.hasEarlier).toBe(true)
    expect(fetchTail).toHaveBeenCalledWith('c1', 50)
    expect(fetchHistory).not.toHaveBeenCalled()
  })

  it('follows next_from when the last page was cut short', async () => {
    vi.mocked(fetchTail).mockResolvedValueOnce(page([0, 1], 2))
    vi.mocked(fetchHistory).mockResolvedValueOnce(page([2]))
    const { result } = renderHook(() => useChat('c1', identity, null))
    await waitFor(() => expect(result.current.loaded).toBe(true))
    expect(sequences(result)).toEqual([0, 1, 2])
    expect(fetchHistory).toHaveBeenCalledWith('c1', 2, 50)
  })

  it('loads earlier messages on request, up to the beginning', async () => {
    const result = await loadedHook([60, 61])
    vi.mocked(fetchHistory).mockResolvedValueOnce(page([10, 11], 12)).mockResolvedValueOnce(page([12], 60))
    await act(() => result.current.loadEarlier())
    expect(fetchHistory).toHaveBeenNthCalledWith(1, 'c1', 10, 50)
    expect(fetchHistory).toHaveBeenNthCalledWith(2, 'c1', 12, 48)
    expect(sequences(result)).toEqual([10, 11, 12, 60, 61])

    vi.mocked(fetchHistory).mockResolvedValueOnce(page([0], 10))
    await act(() => result.current.loadEarlier())
    expect(fetchHistory).toHaveBeenLastCalledWith('c1', 0, 10)
    expect(result.current.hasEarlier).toBe(false)
  })

  it('fetches new entries when one is announced', async () => {
    const result = await loadedHook([0])
    vi.mocked(fetchHistory).mockResolvedValueOnce(page([1]))
    await announce(1)
    await waitFor(() => expect(sequences(result)).toEqual([0, 1]))
    expect(fetchHistory).toHaveBeenLastCalledWith('c1', 1, 50)
  })

  it('folds announcements that arrive during a fetch into one more fetch', async () => {
    const result = await loadedHook([0])
    let finish: (p: ReturnType<typeof page>) => void = () => {}
    vi.mocked(fetchHistory)
      .mockReturnValueOnce(new Promise((resolve) => (finish = resolve)))
      .mockResolvedValueOnce(page([2, 3]))
    await announce(1)
    await announce(2)
    await announce(3)
    await act(async () => finish(page([1])))
    await waitFor(() => expect(sequences(result)).toEqual([0, 1, 2, 3]))
    expect(fetchHistory).toHaveBeenCalledTimes(2)
  })

  it('ignores events for other chats or other kinds', async () => {
    await loadedHook([0])
    await announce(1, 'other-chat')
    await act(async () => {
      stream.onEvent({ kind: 'snapshot_created', chat_id: 'c1', sequence: 1, entry_hash: 'h' })
    })
    expect(fetchHistory).not.toHaveBeenCalled()
  })

  it('catches up on what was missed after a reconnect', async () => {
    const result = await loadedHook([0])
    act(() => stream.onDisconnect?.())
    expect(result.current.connection).toBe('reconnecting')

    vi.mocked(fetchHistory).mockResolvedValueOnce(page([1, 2]))
    await act(async () => stream.onOpen?.())
    expect(result.current.connection).toBe('live')
    await waitFor(() => expect(sequences(result)).toEqual([0, 1, 2]))
  })

  it('recovers from a failed first load once the stream connects', async () => {
    vi.mocked(fetchTail).mockRejectedValueOnce(new Error('boom')).mockResolvedValueOnce(page([0]))
    const { result } = renderHook(() => useChat('c1', identity, null))
    await waitFor(() => expect(result.current.error).toBe('boom'))
    expect(result.current.loaded).toBe(false)

    await act(async () => stream.onOpen?.())
    await waitFor(() => expect(result.current.loaded).toBe(true))
    expect(result.current.error).toBeNull()
  })

  it('signs and submits a message, then shows the stored entry', async () => {
    const result = await loadedHook()
    vi.mocked(sendText).mockResolvedValueOnce(entry(0))
    let ok: boolean | undefined
    await act(async () => {
      ok = await result.current.send('hello')
    })
    expect(ok).toBe(true)
    const [chatId, wire] = vi.mocked(sendText).mock.calls[0]
    expect(chatId).toBe('c1')
    expect(wire).toMatchObject({ chat_id: 'c1', sender_id: 'alice', encrypted: false })
    expect(atob(wire.content)).toBe('hello')
    expect(wire.signature).toBeTruthy()
    expect(sequences(result)).toEqual([0])
  })

  it('encrypts text when the chat has a content key', async () => {
    const result = await loadedHook([], contentKey)
    vi.mocked(sendText).mockResolvedValueOnce(entry(0))
    await act(() => result.current.send('secret'))
    expect(encrypt).toHaveBeenCalledWith(contentKey, expect.anything())
    const [, wire] = vi.mocked(sendText).mock.calls[0]
    expect(wire.encrypted).toBe(true)
    expect(atob(wire.content)).not.toBe('secret')
  })

  it('does not skip messages others wrote just before ours', async () => {
    const result = await loadedHook([0])
    vi.mocked(sendText).mockResolvedValueOnce(entry(3))
    vi.mocked(fetchHistory).mockResolvedValueOnce(page([1, 2, 3]))
    await act(() => result.current.send('hello'))
    await waitFor(() => expect(sequences(result)).toEqual([0, 1, 2, 3]))
  })

  it('reports a failed send so the draft can be kept', async () => {
    const result = await loadedHook()
    vi.mocked(sendText).mockRejectedValueOnce(new Error('rejected'))
    let ok: boolean | undefined
    await act(async () => {
      ok = await result.current.send('hello')
    })
    expect(ok).toBe(false)
    expect(result.current.error).toBe('rejected')
  })

  it('rejects text above the limit without calling the API', async () => {
    const result = await loadedHook()
    await act(() => result.current.send('x'.repeat(64 * 1024 + 1)))
    expect(result.current.error).toMatch(/longer than 64 KiB/)
    expect(sendText).not.toHaveBeenCalled()
  })

  it('closes the stream on unmount', async () => {
    vi.mocked(fetchTail).mockResolvedValueOnce(page([]))
    const { result, unmount } = renderHook(() => useChat('c1', identity, null))
    await waitFor(() => expect(result.current.loaded).toBe(true))
    expect(closeStream).not.toHaveBeenCalled()
    unmount()
    expect(closeStream).toHaveBeenCalledTimes(1)
  })

  describe('history already read', () => {
    it('remembers the last entry and signs it into the next message', async () => {
      const result = await loadedHook([3, 4])
      expect(loadCheckpoint('c1')).toEqual({ sequence: 4, entry_hash: 'hash-4' })

      vi.mocked(sendText).mockResolvedValueOnce(entry(5))
      await act(() => result.current.send('hi'))
      expect(vi.mocked(sendText).mock.calls[0][1]).toMatchObject({
        schema_version: 2,
        seen: { sequence: 4, entry_hash: 'hash-4' },
      })
      expect(loadCheckpoint('c1')).toEqual({ sequence: 5, entry_hash: 'hash-5' })
    })

    it('says nothing was seen in an empty chat', async () => {
      const result = await loadedHook()
      vi.mocked(sendText).mockResolvedValueOnce(entry(0))
      await act(() => result.current.send('first'))
      expect(vi.mocked(sendText).mock.calls[0][1]).not.toHaveProperty('seen')
    })

    it.each([
      ['missing', null],
      ['rewritten', 'other-hash'],
    ])('reports it as %s and loads the new version only when accepted', async (problem, hash) => {
      saveCheckpoint('c1', { sequence: 9, entry_hash: 'hash-9' })
      vi.mocked(fetchEntryHash).mockResolvedValue(hash)
      vi.mocked(fetchTail).mockResolvedValue(page([0]))
      const { result } = renderHook(() => useChat('c1', identity, null))
      await waitFor(() => expect(result.current.historyProblem).toBe(problem))
      expect(fetchTail).not.toHaveBeenCalled()
      expect(loadCheckpoint('c1')?.sequence).toBe(9)

      act(() => result.current.acceptHistory())
      await waitFor(() => expect(sequences(result)).toEqual([0]))
      expect(result.current.historyProblem).toBeNull()
      expect(loadCheckpoint('c1')?.sequence).toBe(0)
    })

    it('notices a server that comes back without its data', async () => {
      const result = await loadedHook([0, 1])
      vi.mocked(fetchEntryHash).mockResolvedValue(null)
      await act(async () => stream.onOpen?.())
      expect(result.current.historyProblem).toBe('missing')
    })

    it('compares again when the node does not know what was read', async () => {
      const result = await loadedHook([0, 1])
      vi.mocked(sendText).mockRejectedValueOnce(new ApiRequestError(409, 'unknown history'))
      vi.mocked(fetchEntryHash).mockResolvedValue(null)
      await act(() => result.current.send('hi'))
      await waitFor(() => expect(result.current.historyProblem).toBe('missing'))
    })
  })

  describe('sendAttachment', () => {
    function makeFile(name: string, type: string, size = 1024): File {
      return new File([new Uint8Array(size)], name, { type })
    }

    it('encrypts and posts an image to /photos', async () => {
      const result = await loadedHook([], contentKey)
      vi.mocked(sendPhoto).mockResolvedValueOnce(entry(0))
      await act(() => result.current.sendAttachment(makeFile('cat.jpg', 'image/jpeg')))
      expect(encrypt).toHaveBeenCalledWith(contentKey, expect.any(Uint8Array))
      const [chatId, wire] = vi.mocked(sendPhoto).mock.calls[0]
      expect(chatId).toBe('c1')
      expect(wire).toMatchObject({ content_type: 'image/jpeg', filename: 'cat.jpg', encrypted: true })
      expect(sendVideo).not.toHaveBeenCalled()
      expect(sequences(result)).toEqual([0])
    })

    it('posts a video to /videos', async () => {
      const result = await loadedHook([], contentKey)
      vi.mocked(sendVideo).mockResolvedValueOnce(entry(0))
      await act(() => result.current.sendAttachment(makeFile('clip.mp4', 'video/mp4')))
      expect(sendVideo).toHaveBeenCalledTimes(1)
      expect(sendPhoto).not.toHaveBeenCalled()
    })

    it.each([
      ['an oversize photo', makeFile('huge.jpg', 'image/jpeg', 10 * 1024 * 1024 + 1), /larger than 10 MiB/],
      ['an oversize video', makeFile('huge.mp4', 'video/mp4', 50 * 1024 * 1024 + 1), /larger than 50 MiB/],
      ['an unsupported type', makeFile('doc.pdf', 'application/pdf'), /only photos and videos/i],
    ])('rejects %s without calling the API', async (_name, file, message) => {
      const result = await loadedHook([], contentKey)
      await act(() => result.current.sendAttachment(file))
      expect(result.current.error).toMatch(message)
      expect(encrypt).not.toHaveBeenCalled()
      expect(sendPhoto).not.toHaveBeenCalled()
      expect(sendVideo).not.toHaveBeenCalled()
    })

    it('never sends an attachment unencrypted', async () => {
      const result = await loadedHook()
      await act(() => result.current.sendAttachment(makeFile('cat.jpg', 'image/jpeg')))
      expect(result.current.error).toMatch(/encryption key/)
      expect(sendPhoto).not.toHaveBeenCalled()
    })
  })
})

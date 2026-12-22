import { useCallback, useEffect, useRef, useState } from 'react'
import {
  ApiRequestError,
  fetchEntryHash,
  fetchHistory,
  fetchTail,
  sendPhoto,
  sendText,
  sendVideo,
} from '../api/client'
import { openStream } from '../api/stream'
import type { EntryRef, LogEntry } from '../api/types'
import { encrypt } from '../crypto/aesgcm'
import { sign } from '../crypto/ed25519'
import {
  CONTENT_TYPE_TEXT,
  newMessage,
  signingPayload,
  toWireFormat,
  type SignedMessageJSON,
} from '../crypto/signedMessage'
import { useTranslation } from '../i18n/LanguageContext'
import type { Identity } from '../identity/types'
import { loadCheckpoint, saveCheckpoint } from './checkpoint'
import type { HistoryProblem } from './HistoryAlert'

const PAGE_SIZE = 50

// Mirrors the limits in internal/service — checked client-side for fast
// feedback; the server enforces them regardless.
const MIB = 1024 * 1024
const MAX_TEXT_BYTES = 64 * 1024
const MAX_PHOTO_BYTES = 10 * MIB
const MAX_VIDEO_BYTES = 50 * MIB

export type ConnectionState = 'connecting' | 'live' | 'reconnecting'

function errorMessage(err: unknown): string {
  return err instanceof Error ? err.message : String(err)
}

/** Merges entries by sequence, so the same entry arriving twice (from our own
 * send and from the live stream) appears once. */
function merge(current: LogEntry[], incoming: LogEntry[]): LogEntry[] {
  const known = new Set(current.map((e) => e.sequence))
  const fresh = incoming.filter((e) => !known.has(e.sequence))
  if (fresh.length === 0) return current
  return [...current, ...fresh].sort((a, b) => a.sequence - b.sequence)
}

/** One mounted chat. `next` is the first sequence not loaded yet, or null until
 * the first page arrives. */
interface Session {
  cancelled: boolean
  next: number | null
  /** The last entry read, now or on an earlier visit. */
  lastRead: EntryRef | null
  /** Set until the server has shown that it still has `lastRead`. */
  mustCompare: boolean
  syncing: boolean
  syncAgain: boolean
}

/** Loads a chat from its end, follows it live and sends messages to it. When a
 * content key is given, everything sent is encrypted with it. The chat must not
 * change while the component is mounted; App remounts ChatView for every chat. */
export function useChat(chatId: string, identity: Identity, contentKey: Uint8Array | null) {
  const [messages, setMessages] = useState<LogEntry[]>([])
  const [loaded, setLoaded] = useState(false)
  const [connection, setConnection] = useState<ConnectionState>('connecting')
  const [error, setError] = useState<string | null>(null)
  const [historyProblem, setHistoryProblem] = useState<HistoryProblem | null>(null)
  const sessionRef = useRef<Session | null>(null)
  const { t } = useTranslation()

  const markRead = useCallback(
    (session: Session, entry: LogEntry) => {
      session.next = entry.sequence + 1
      session.lastRead = { sequence: entry.sequence, entry_hash: entry.entry_hash }
      saveCheckpoint(chatId, session.lastRead)
    },
    [chatId],
  )

  // Loads everything from `next` to the tip. Calls that arrive while one is
  // running are folded into a single follow-up pass. Stops as soon as the server
  // turns out to have lost or changed something already read.
  const sync = useCallback(
    async (session: Session) => {
      if (session.syncing) {
        session.syncAgain = true
        return
      }
      session.syncing = true
      try {
        do {
          session.syncAgain = false
          if (session.mustCompare && session.lastRead) {
            const hash = await fetchEntryHash(chatId, session.lastRead.sequence)
            if (session.cancelled) return
            if (hash !== session.lastRead.entry_hash) {
              setHistoryProblem(hash === null ? 'missing' : 'rewritten')
              setError(null)
              return
            }
          }
          session.mustCompare = false
          let more = true
          while (more) {
            const page =
              session.next === null
                ? await fetchTail(chatId, PAGE_SIZE)
                : await fetchHistory(chatId, session.next, PAGE_SIZE)
            if (session.cancelled) return
            const last = page.messages.at(-1)
            if (last) markRead(session, last)
            else session.next ??= 0
            setMessages((prev) => merge(prev, page.messages))
            more = page.next_from !== null
          }
        } while (session.syncAgain)
        setLoaded(true)
        setError(null)
      } catch (err) {
        if (!session.cancelled) setError(errorMessage(err))
      } finally {
        session.syncing = false
      }
    },
    [chatId, markRead],
  )

  useEffect(() => {
    const session: Session = {
      cancelled: false,
      next: null,
      lastRead: loadCheckpoint(chatId),
      mustCompare: true,
      syncing: false,
      syncAgain: false,
    }
    sessionRef.current = session

    // oxlint-disable-next-line react/set-state-in-effect -- sync sets state only after a response
    void sync(session)
    const close = openStream(chatId, {
      // The server subscribes before completing the handshake, so a sync that
      // starts after onOpen cannot miss anything.
      onOpen: () => {
        setConnection('live')
        session.mustCompare = true // the server may have restarted without its data
        void sync(session)
      },
      onDisconnect: () => setConnection('reconnecting'),
      onEvent: (evt) => {
        if (evt.chat_id === chatId && evt.kind === 'entry_appended') void sync(session)
      },
    })
    return () => {
      session.cancelled = true
      close()
    }
  }, [chatId, sync])

  /** Forgets what was read before and starts over with the server's version. */
  const acceptHistory = useCallback(() => {
    const session = sessionRef.current
    if (!session) return
    session.next = null
    session.lastRead = null
    saveCheckpoint(chatId, null)
    setHistoryProblem(null)
    setMessages([])
    setLoaded(false)
    void sync(session)
  }, [chatId, sync])

  const firstSequence = messages[0]?.sequence ?? 0

  const loadEarlier = useCallback(async () => {
    const session = sessionRef.current
    if (!session || firstSequence === 0) return
    try {
      const earlier: LogEntry[] = []
      let from: number | null = Math.max(0, firstSequence - PAGE_SIZE)
      while (from !== null && from < firstSequence) {
        const page = await fetchHistory(chatId, from, firstSequence - from)
        earlier.push(...page.messages)
        from = page.next_from
      }
      if (!session.cancelled) setMessages((prev) => merge(prev, earlier))
    } catch (err) {
      if (!session.cancelled) setError(errorMessage(err))
    }
  }, [chatId, firstSequence])

  // Encrypts (when there is a key), signs and submits. Resolves to whether the
  // message was stored, so the composer knows if it may clear the draft.
  const submit = useCallback(
    async (
      plaintext: Uint8Array,
      contentType: string,
      filename: string,
      post: (chatId: string, msg: SignedMessageJSON) => Promise<LogEntry>,
    ) => {
      const session = sessionRef.current
      try {
        const content = contentKey ? await encrypt(contentKey, plaintext) : plaintext
        const msg = newMessage(
          chatId,
          identity.senderId,
          identity.publicKey,
          content,
          contentType,
          filename,
          contentKey !== null,
          session?.lastRead ?? null,
        )
        const signature = await sign(signingPayload(msg), identity.secretKey)
        const entry = await post(chatId, toWireFormat(msg, signature))
        if (session && !session.cancelled) {
          setError(null)
          if (entry.sequence === session.next) {
            markRead(session, entry)
            setMessages((prev) => merge(prev, [entry]))
          } else {
            void sync(session) // others wrote in between; load those too
          }
        }
        return true
      } catch (err) {
        setError(errorMessage(err))
        if (session && err instanceof ApiRequestError && err.status === 409) {
          session.mustCompare = true // the server does not know what we have read
          void sync(session)
        }
        return false
      }
    },
    [chatId, identity, contentKey, markRead, sync],
  )

  const send = useCallback(
    async (text: string) => {
      const content = new TextEncoder().encode(text)
      if (content.length > MAX_TEXT_BYTES) {
        setError(t('error.textTooLong', { kib: MAX_TEXT_BYTES / 1024 }))
        return false
      }
      return submit(content, CONTENT_TYPE_TEXT, '', sendText)
    },
    [submit, t],
  )

  const sendAttachment = useCallback(
    async (file: File) => {
      const isImage = file.type.startsWith('image/')
      if (!isImage && !file.type.startsWith('video/')) {
        setError(t('error.unsupportedFile'))
        return false
      }
      if (!contentKey) {
        setError(t('chatView.attachTitleNoKey'))
        return false
      }
      const maxBytes = isImage ? MAX_PHOTO_BYTES : MAX_VIDEO_BYTES
      if (file.size > maxBytes) {
        setError(t('error.fileTooLarge', { mib: maxBytes / MIB }))
        return false
      }
      const content = new Uint8Array(await file.arrayBuffer())
      return submit(content, file.type, file.name, isImage ? sendPhoto : sendVideo)
    },
    [contentKey, submit, t],
  )

  return {
    messages,
    loaded,
    connection,
    error,
    historyProblem,
    acceptHistory,
    hasEarlier: firstSequence > 0,
    loadEarlier,
    send,
    sendAttachment,
  }
}

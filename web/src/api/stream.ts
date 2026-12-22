import type { StreamEvent } from './types'

const MIN_RETRY_MS = 500
const MAX_RETRY_MS = 15_000

export interface StreamHandlers {
  onEvent: (evt: StreamEvent) => void
  /** Called on every (re)connection. Events may have been missed before it, so
   * callers should catch up from the REST history endpoint. */
  onOpen?: () => void
  /** Called when the connection drops; a retry is already scheduled. */
  onDisconnect?: () => void
}

/** Keeps a WebSocket to /chats/{chatID}/ws open, reconnecting with exponential
 * backoff, until the returned function is called. Malformed frames are ignored:
 * the stream only announces changes, the REST history is the source of truth. */
export function openStream(chatId: string, handlers: StreamHandlers): () => void {
  const proto = location.protocol === 'https:' ? 'wss:' : 'ws:'
  const url = `${proto}//${location.host}/chats/${encodeURIComponent(chatId)}/ws`

  let socket: WebSocket
  let retryTimer: ReturnType<typeof setTimeout> | undefined
  let retryDelay = MIN_RETRY_MS
  let closed = false

  const connect = () => {
    socket = new WebSocket(url)
    socket.onopen = () => {
      if (closed) return
      retryDelay = MIN_RETRY_MS
      handlers.onOpen?.()
    }
    socket.onmessage = (e) => {
      if (closed) return
      let evt: StreamEvent
      try {
        evt = JSON.parse(e.data)
      } catch {
        return
      }
      handlers.onEvent(evt)
    }
    // A failed connection attempt also ends in a close event.
    socket.onclose = () => {
      if (closed) return
      handlers.onDisconnect?.()
      retryTimer = setTimeout(connect, retryDelay)
      retryDelay = Math.min(retryDelay * 2, MAX_RETRY_MS)
    }
  }
  connect()

  return () => {
    closed = true
    clearTimeout(retryTimer)
    socket.close()
  }
}

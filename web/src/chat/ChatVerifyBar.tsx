import { useState } from 'react'
import { verifyChat } from '../api/client'

interface Props {
  chatId: string
}

type Status =
  | { kind: 'idle' }
  | { kind: 'checking' }
  | { kind: 'done'; valid: boolean; entries: number; reason?: string }
  | { kind: 'error'; message: string }

/** Walks the full hash chain and every signature server-side via GET
 * /chats/{chatID}/verify, and reports the result. */
export function ChatVerifyBar({ chatId }: Props) {
  const [status, setStatus] = useState<Status>({ kind: 'idle' })

  const check = async () => {
    setStatus({ kind: 'checking' })
    try {
      const result = await verifyChat(chatId)
      setStatus({ kind: 'done', valid: result.valid, entries: result.entries, reason: result.reason })
    } catch (err) {
      setStatus({ kind: 'error', message: err instanceof Error ? err.message : String(err) })
    }
  }

  return (
    <div className="chat-verify-bar">
      <button type="button" onClick={() => void check()} disabled={status.kind === 'checking'}>
        {status.kind === 'checking' ? 'Verifying…' : 'Verify chat'}
      </button>
      {status.kind === 'done' && (
        <span className={status.valid ? 'chat-verify-valid' : 'chat-verify-invalid'}>
          {status.valid
            ? `valid — ${status.entries} entries`
            : `invalid — ${status.reason ?? 'unknown reason'}`}
        </span>
      )}
      {status.kind === 'error' && <span className="chat-verify-invalid">{status.message}</span>}
    </div>
  )
}

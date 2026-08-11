import { useState } from 'react'
import { verifyChat } from '../api/client'
import { useTranslation } from '../i18n/LanguageContext'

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
  const { t } = useTranslation()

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
      <button
        type="button"
        onClick={() => void check()}
        disabled={status.kind === 'checking'}
        title={t('chatVerify.buttonTitle')}
      >
        {status.kind === 'checking' ? t('chatVerify.checking') : t('chatVerify.button')}
      </button>
      {status.kind === 'done' && (
        <span className={status.valid ? 'chat-verify-valid' : 'chat-verify-invalid'}>
          {status.valid
            ? t('chatVerify.valid', { entries: status.entries })
            : t('chatVerify.invalid', { reason: status.reason ?? t('verify.unknownReason') })}
        </span>
      )}
      {status.kind === 'error' && <span className="chat-verify-invalid">{status.message}</span>}
    </div>
  )
}

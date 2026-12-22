import { useState } from 'react'
import { useTranslation } from '../i18n/LanguageContext'
import { loadCheckpoint } from './checkpoint'
import { verifyChat, type ChatVerification } from './verifyChat'

interface Props {
  chatId: string
}

type Status =
  | { kind: 'idle' | 'checking' }
  | { kind: 'done'; result: ChatVerification }
  | { kind: 'error'; message: string }

/** Downloads the full log and verifies it in the browser. */
export function ChatVerifyBar({ chatId }: Props) {
  const [status, setStatus] = useState<Status>({ kind: 'idle' })
  const { t } = useTranslation()

  const check = async () => {
    setStatus({ kind: 'checking' })
    try {
      setStatus({ kind: 'done', result: await verifyChat(chatId, loadCheckpoint(chatId)) })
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
      {status.kind === 'done' &&
        (status.result.valid ? (
          <span className="verify-valid">
            ✓ {t('chatVerify.valid', { entries: status.result.entries })}
          </span>
        ) : (
          <span className="verify-invalid" role="alert">
            ✗{' '}
            {t('chatVerify.invalid', {
              sequence: status.result.sequence,
              reason: t(`verify.failure.${status.result.failure}`),
            })}
          </span>
        ))}
      {status.kind === 'error' && <span className="verify-invalid">{status.message}</span>}
    </div>
  )
}

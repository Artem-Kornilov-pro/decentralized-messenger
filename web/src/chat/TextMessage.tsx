import { useEffect, useState } from 'react'
import type { LogEntry } from '../api/types'
import { decrypt } from '../crypto/aesgcm'
import { base64ToBytes } from '../crypto/base64'
import { useTranslation } from '../i18n/LanguageContext'

interface Props {
  entry: LogEntry
  contentKey: Uint8Array | null
}

type State = { kind: 'loading' | 'no-key' | 'error' } | { kind: 'ready'; text: string }

/** Shows a text message, decrypting it first when needed. */
export function TextMessage({ entry, contentKey }: Props) {
  const { content, encrypted } = entry.message
  const [state, setState] = useState<State>({ kind: 'loading' })
  const { t } = useTranslation()

  useEffect(() => {
    let cancelled = false
    const read = async (): Promise<State> => {
      if (encrypted && !contentKey) return { kind: 'no-key' }
      try {
        const bytes = base64ToBytes(content)
        const plaintext = encrypted && contentKey ? await decrypt(contentKey, bytes) : bytes
        return { kind: 'ready', text: new TextDecoder().decode(plaintext) }
      } catch {
        return { kind: 'error' }
      }
    }
    void read().then((next) => {
      if (!cancelled) setState(next)
    })
    return () => {
      cancelled = true
    }
  }, [content, encrypted, contentKey])

  if (state.kind === 'ready') return <span className="text">{state.text}</span>
  return (
    <span className="media-placeholder">
      {state.kind === 'loading' && '…'}
      {state.kind === 'no-key' && t('text.noKey')}
      {state.kind === 'error' && t(encrypted ? 'text.error' : 'chatView.unreadable')}
    </span>
  )
}

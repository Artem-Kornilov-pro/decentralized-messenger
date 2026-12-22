import { useState } from 'react'
import { bytesToBase64 } from '../crypto/base64'
import { useTranslation } from '../i18n/LanguageContext'

interface Props {
  contentKey: Uint8Array | null
  onGenerate: () => void
  onSetFromBase64: (b64: string) => void
}

/** Manages the chat's encryption key: shows the current key for copying, accepts
 * one pasted from another participant, or generates a new one. The server never
 * sees this key — share it out of band. */
export function ContentKeyPanel({ contentKey, onGenerate, onSetFromBase64 }: Props) {
  const [pasted, setPasted] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [copied, setCopied] = useState(false)
  const { t } = useTranslation()

  const currentB64 = contentKey ? bytesToBase64(contentKey) : ''

  const copy = async () => {
    await navigator.clipboard.writeText(currentB64)
    setCopied(true)
    setTimeout(() => setCopied(false), 2000)
  }

  // Losing the only copy of a key makes everything encrypted with it unreadable.
  const mayReplace = () => !contentKey || window.confirm(t('contentKey.confirmReplace'))

  const usePasted = () => {
    setError(null)
    if (!mayReplace()) return
    try {
      onSetFromBase64(pasted)
      setPasted('')
    } catch {
      setError(t('contentKey.invalidKey'))
    }
  }

  const generate = () => {
    if (mayReplace()) onGenerate()
  }

  return (
    <details className="content-key-panel">
      <summary>
        {contentKey ? '🔒' : '🔓'} {t('contentKey.title')}:{' '}
        {t(contentKey ? 'contentKey.active' : 'contentKey.inactive')}
      </summary>
      <p className="hint">{t('contentKey.explain')}</p>

      {contentKey ? (
        <div className="content-key-current">
          <input readOnly value={currentB64} aria-label={t('contentKey.label')} />
          <button type="button" onClick={() => void copy()}>
            {copied ? t('contentKey.copied') : t('contentKey.copy')}
          </button>
        </div>
      ) : (
        <p className="content-key-missing">{t('contentKey.missing')}</p>
      )}

      <div className="content-key-paste">
        <input
          value={pasted}
          onChange={(e) => setPasted(e.target.value)}
          placeholder={t('contentKey.pastePlaceholder')}
          aria-label={t('contentKey.pastePlaceholder')}
        />
        <button type="button" onClick={usePasted} disabled={pasted.trim() === ''}>
          {t('contentKey.use')}
        </button>
        <button type="button" onClick={generate}>
          {t('contentKey.generate')}
        </button>
      </div>
      {error && (
        <p className="content-key-error" role="alert">
          {error}
        </p>
      )}
    </details>
  )
}

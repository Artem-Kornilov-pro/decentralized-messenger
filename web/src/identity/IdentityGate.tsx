import { useState } from 'react'
import { useTranslation } from '../i18n/LanguageContext'

interface Props {
  onCreate: (senderId: string) => Promise<unknown>
}

/** Shown when no local identity exists: pick a display name, generate an
 * Ed25519 key pair, persist it locally. The private key never leaves this
 * browser. */
export function IdentityGate({ onCreate }: Props) {
  const [senderId, setSenderId] = useState('')
  const [busy, setBusy] = useState(false)
  const { t } = useTranslation()

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    const trimmed = senderId.trim()
    if (!trimmed) return
    setBusy(true)
    try {
      await onCreate(trimmed)
    } finally {
      setBusy(false)
    }
  }

  return (
    <form className="identity-gate" onSubmit={submit}>
      <h1>Decentralized Messenger</h1>
      <p>{t('identity.description')}</p>
      <input
        value={senderId}
        onChange={(e) => setSenderId(e.target.value)}
        placeholder={t('identity.placeholder')}
        aria-label={t('identity.placeholder')}
        maxLength={40}
        autoFocus
      />
      <button type="submit" disabled={busy || senderId.trim() === ''}>
        {busy ? t('identity.submitBusy') : t('identity.submit')}
      </button>
      <p className="hint">{t('identity.hint')}</p>
    </form>
  )
}

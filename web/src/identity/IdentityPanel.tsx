import { useState } from 'react'
import { bytesToBase64 } from '../crypto/base64'
import { useTranslation } from '../i18n/LanguageContext'
import { MIN_PASSPHRASE_LENGTH } from './backup'
import { fullFingerprint } from './fingerprint'
import type { Identity } from './types'

interface Props {
  identity: Identity
  /** Returns the contents of an encrypted backup file. */
  onBackup: (passphrase: string) => Promise<string>
  onReset: () => void
}

function download(filename: string, text: string) {
  const url = URL.createObjectURL(new Blob([text], { type: 'application/json' }))
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  link.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

/** The user's own fingerprint, backup and reset. */
export function IdentityPanel({ identity, onBackup, onReset }: Props) {
  const [passphrase, setPassphrase] = useState('')
  const [busy, setBusy] = useState(false)
  const { t } = useTranslation()

  const backUp = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true)
    try {
      download(`messenger-${identity.senderId}.json`, await onBackup(passphrase))
      setPassphrase('')
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="card identity-panel" aria-label={t('app.identity')}>
      <p>{t('app.yourKey')}</p>
      <code className="full-fingerprint">{fullFingerprint(bytesToBase64(identity.publicKey))}</code>
      <p className="hint">{t('backup.explain')}</p>
      <form className="card-actions" onSubmit={(e) => void backUp(e)}>
        <input
          type="password"
          autoComplete="new-password"
          value={passphrase}
          onChange={(e) => setPassphrase(e.target.value)}
          minLength={MIN_PASSPHRASE_LENGTH}
          required
          placeholder={t('backup.newPassphrase', { min: MIN_PASSPHRASE_LENGTH })}
          aria-label={t('backup.newPassphrase', { min: MIN_PASSPHRASE_LENGTH })}
        />
        <button type="submit" disabled={busy || passphrase.length < MIN_PASSPHRASE_LENGTH}>
          {t(busy ? 'backup.busy' : 'backup.download')}
        </button>
        <button type="button" className="danger" onClick={onReset}>
          {t('app.resetIdentity')}
        </button>
      </form>
    </section>
  )
}

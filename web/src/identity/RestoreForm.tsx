import { useState } from 'react'
import { useTranslation } from '../i18n/LanguageContext'
import { BackupError } from './backup'

interface Props {
  onRestore: (file: string, passphrase: string) => Promise<void>
}

/** Brings back an identity from a backup file. */
export function RestoreForm({ onRestore }: Props) {
  const [file, setFile] = useState<File | null>(null)
  const [passphrase, setPassphrase] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const { t } = useTranslation()

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!file) return
    setBusy(true)
    setError(null)
    try {
      await onRestore(await file.text(), passphrase)
    } catch (err) {
      const reason = err instanceof BackupError ? err.reason : 'format'
      setError(t(reason === 'passphrase' ? 'backup.wrongPassphrase' : 'backup.notABackup'))
      setBusy(false)
    }
  }

  return (
    <details className="restore">
      <summary>{t('backup.restoreTitle')}</summary>
      <form onSubmit={(e) => void submit(e)}>
        <input
          type="file"
          accept="application/json,.json"
          aria-label={t('backup.file')}
          onChange={(e) => setFile(e.target.files?.[0] ?? null)}
        />
        <input
          type="password"
          autoComplete="current-password"
          value={passphrase}
          onChange={(e) => setPassphrase(e.target.value)}
          placeholder={t('backup.passphrase')}
          aria-label={t('backup.passphrase')}
        />
        <button type="submit" disabled={busy || !file || passphrase === ''}>
          {t(busy ? 'backup.busy' : 'backup.restore')}
        </button>
        {error && (
          <p className="chat-error" role="alert">
            {error}
          </p>
        )}
      </form>
    </details>
  )
}

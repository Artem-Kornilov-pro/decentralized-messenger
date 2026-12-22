import { fullFingerprint } from '../identity/fingerprint'
import { useTranslation } from '../i18n/LanguageContext'
import type { SenderStatus } from './contacts'

interface Props {
  name: string
  publicKey: string
  status: SenderStatus
  onSetTrusted: (trusted: boolean) => void
  onClose: () => void
}

/** Shows an author's full key fingerprint and lets the user confirm it. */
export function ContactCard({ name, publicKey, status, onSetTrusted, onClose }: Props) {
  const { t } = useTranslation()
  return (
    <section className="card" aria-label={t('contact.title')}>
      <p>
        <strong>{name}</strong> · {t(`contact.status.${status}`)}
      </p>
      <code className="full-fingerprint">{fullFingerprint(publicKey)}</code>
      <p className="hint">{t(status === 'self' ? 'contact.explainSelf' : 'contact.explain')}</p>
      <div className="card-actions">
        {status === 'trusted' && (
          <button type="button" onClick={() => onSetTrusted(false)}>
            {t('contact.distrust')}
          </button>
        )}
        {(status === 'known' || status === 'impostor') && (
          <button type="button" className="primary" onClick={() => onSetTrusted(true)}>
            {t('contact.trust')}
          </button>
        )}
        <button type="button" onClick={onClose}>
          {t('contact.close')}
        </button>
      </div>
    </section>
  )
}

import { useTranslation } from '../i18n/LanguageContext'
import type { Invite } from './invite'

interface Props {
  invite: Invite | 'damaged'
  /** Whether accepting replaces a different key this browser has for the chat. */
  replacesKey: boolean
  onAccept: (invite: Invite) => void
  onDismiss: () => void
}

/** Asks before joining a chat from a link: anyone can make such a link. */
export function InviteCard({ invite, replacesKey, onAccept, onDismiss }: Props) {
  const { t } = useTranslation()
  return (
    <section className="card" aria-label={t('invite.title')}>
      {invite === 'damaged' ? (
        <p>{t('invite.damaged')}</p>
      ) : (
        <p>
          {t(invite.key ? 'invite.encrypted' : 'invite.plain')} <strong>{invite.chatId}</strong>
        </p>
      )}
      {replacesKey && <p className="warning">{t('invite.replacesKey')}</p>}
      <div className="card-actions">
        {invite !== 'damaged' && (
          <button type="button" className="primary" onClick={() => onAccept(invite)}>
            {t('invite.accept')}
          </button>
        )}
        <button type="button" onClick={onDismiss}>
          {t('invite.dismiss')}
        </button>
      </div>
    </section>
  )
}

import { useState } from 'react'
import { buildInviteLink } from '../chats/invite'
import { useTranslation } from '../i18n/LanguageContext'

interface Props {
  chatId: string
  contentKey: Uint8Array | null
}

/** Copies a link that opens this chat, including its key if there is one. */
export function InviteButton({ chatId, contentKey }: Props) {
  const [copied, setCopied] = useState(false)
  const { t } = useTranslation()

  const copy = async () => {
    const { origin, pathname } = window.location
    await navigator.clipboard.writeText(
      buildInviteLink(origin + pathname, { chatId, key: contentKey }),
    )
    setCopied(true)
    setTimeout(() => setCopied(false), 2000)
  }

  return (
    <button
      type="button"
      onClick={() => void copy()}
      title={t(contentKey ? 'invite.copyTitleKey' : 'invite.copyTitle')}
    >
      {copied ? t('invite.copied') : t('invite.copy')}
    </button>
  )
}

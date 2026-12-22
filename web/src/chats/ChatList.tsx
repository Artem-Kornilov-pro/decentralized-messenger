import { useState } from 'react'
import { useTranslation } from '../i18n/LanguageContext'

interface Props {
  chatIds: string[]
  activeChatId: string | null
  onSelect: (chatId: string) => void
  onJoin: (chatId: string) => void
  /** Creates an encrypted chat with an unguessable ID based on the given name. */
  onCreate: (name: string) => void
  onLeave: (chatId: string) => void
}

/** Sidebar of chats the user has joined, plus a form to join (or implicitly
 * create) another by ID. Membership is a local convenience only — the server
 * has no concept of it. */
export function ChatList({ chatIds, activeChatId, onSelect, onJoin, onCreate, onLeave }: Props) {
  const [draft, setDraft] = useState('')
  const { t } = useTranslation()

  const submit = (e: React.FormEvent) => {
    e.preventDefault()
    const trimmed = draft.trim()
    if (!trimmed) return
    onJoin(trimmed)
    setDraft('')
  }

  return (
    <nav className="chat-list">
      <h2 className="chat-list-title">{t('chatList.title')}</h2>
      <form className="join-chat" onSubmit={submit}>
        <input
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          placeholder={t('chatList.joinPlaceholder')}
          aria-label={t('chatList.joinPlaceholder')}
          maxLength={100}
        />
        <button type="submit" disabled={draft.trim() === ''}>
          {t('chatList.join')}
        </button>
      </form>
      <button
        type="button"
        onClick={() => {
          onCreate(draft)
          setDraft('')
        }}
        title={t('chatList.createTitle')}
      >
        {t('chatList.create')}
      </button>
      <p className="hint">{t('chatList.hint')}</p>

      {chatIds.length === 0 ? (
        <p className="chat-list-empty">{t('chatList.empty')}</p>
      ) : (
        <ul className="chat-list-items">
          {chatIds.map((chatId) => (
            <li key={chatId} className={chatId === activeChatId ? 'active' : ''}>
              <button type="button" className="chat-list-select" onClick={() => onSelect(chatId)}>
                {chatId}
              </button>
              <button
                type="button"
                className="chat-list-leave"
                title={t('chatList.leaveTitle')}
                aria-label={`${t('chatList.leaveTitle')}: ${chatId}`}
                onClick={() => onLeave(chatId)}
              >
                &times;
              </button>
            </li>
          ))}
        </ul>
      )}
    </nav>
  )
}

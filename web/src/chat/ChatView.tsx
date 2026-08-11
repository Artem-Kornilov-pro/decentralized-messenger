import { useRef, useState } from 'react'
import { useChat } from './useChat'
import { useContentKey } from './useContentKey'
import { ContentKeyPanel } from './ContentKeyPanel'
import { MediaMessage } from './MediaMessage'
import { MessageVerify } from './MessageVerify'
import { ChatVerifyBar } from './ChatVerifyBar'
import { base64ToBytes } from '../crypto/base64'
import type { Identity } from '../identity/types'
import { useTranslation } from '../i18n/LanguageContext'

interface Props {
  chatId: string
  identity: Identity
}

function isMedia(contentType: string): boolean {
  return contentType.startsWith('image/') || contentType.startsWith('video/')
}

export function ChatView({ chatId, identity }: Props) {
  const { messages, caughtUp, error, loadMore, send, sendAttachment } = useChat(chatId, identity)
  const { contentKey, generate, setFromBase64 } = useContentKey(chatId)
  const [draft, setDraft] = useState('')
  const [sending, setSending] = useState(false)
  const fileInputRef = useRef<HTMLInputElement>(null)
  const { t } = useTranslation()

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    const text = draft.trim()
    if (!text) return
    setSending(true)
    try {
      await send(text)
      setDraft('')
    } finally {
      setSending(false)
    }
  }

  const attach = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file || !contentKey) return
    await sendAttachment(file, contentKey)
  }

  return (
    <div className="chat-view">
      <ContentKeyPanel contentKey={contentKey} onGenerate={generate} onSetFromBase64={setFromBase64} />
      <ChatVerifyBar chatId={chatId} />

      <div className="chat-status">
        {caughtUp ? t('chatView.statusLive') : t('chatView.statusLoading')}
        {error && <span className="chat-error"> — {error}</span>}
      </div>

      {!caughtUp && (
        <button type="button" onClick={() => void loadMore()}>
          {t('chatView.loadMore')}
        </button>
      )}

      <ul className="message-list">
        {messages.map((entry) => (
          <li key={entry.sequence} className={entry.message.sender_id === identity.senderId ? 'mine' : ''}>
            <span className="sender">{entry.message.sender_id}</span>
            {isMedia(entry.message.content_type) ? (
              <MediaMessage entry={entry} contentKey={contentKey} />
            ) : (
              <span className="text">{decodeText(entry.message.content, t('chatView.unreadable'))}</span>
            )}
            <MessageVerify chatId={chatId} sequence={entry.sequence} />
          </li>
        ))}
      </ul>

      <form className="composer" onSubmit={submit}>
        <input
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          placeholder={t('chatView.composerPlaceholder')}
          autoFocus
        />
        <button type="submit" disabled={sending || draft.trim() === ''}>
          {t('chatView.send')}
        </button>
        <button
          type="button"
          disabled={!contentKey}
          title={contentKey ? t('chatView.attachTitleReady') : t('chatView.attachTitleNoKey')}
          onClick={() => fileInputRef.current?.click()}
        >
          {t('chatView.attach')}
        </button>
        <input
          ref={fileInputRef}
          type="file"
          accept="image/*,video/*"
          onChange={(e) => void attach(e)}
          hidden
        />
      </form>
    </div>
  )
}

function decodeText(base64Content: string, unreadableLabel: string): string {
  try {
    return new TextDecoder().decode(base64ToBytes(base64Content))
  } catch {
    return unreadableLabel
  }
}

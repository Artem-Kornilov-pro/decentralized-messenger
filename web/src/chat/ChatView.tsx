import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { bytesToBase64 } from '../crypto/base64'
import { fingerprint } from '../identity/fingerprint'
import type { Identity } from '../identity/types'
import { useTranslation } from '../i18n/LanguageContext'
import { ChatVerifyBar } from './ChatVerifyBar'
import { ContentKeyPanel } from './ContentKeyPanel'
import { HistoryAlert } from './HistoryAlert'
import { MediaMessage } from './MediaMessage'
import { MessageVerify } from './MessageVerify'
import { TextMessage } from './TextMessage'
import { useChat } from './useChat'
import { useContentKey } from './useContentKey'

interface Props {
  chatId: string
  identity: Identity
}

function isMedia(contentType: string): boolean {
  return contentType.startsWith('image/') || contentType.startsWith('video/')
}

// How close to the end of the list counts as "reading the newest messages".
const STICK_TO_BOTTOM_PX = 80

export function ChatView({ chatId, identity }: Props) {
  const { contentKey, generate, setFromBase64 } = useContentKey(chatId)
  const {
    messages,
    loaded,
    connection,
    error,
    historyProblem,
    acceptHistory,
    hasEarlier,
    loadEarlier,
    send,
    sendAttachment,
  } = useChat(chatId, identity, contentKey)
  const [draft, setDraft] = useState('')
  const [sending, setSending] = useState(false)
  const fileInputRef = useRef<HTMLInputElement>(null)
  const composerRef = useRef<HTMLInputElement>(null)
  const listRef = useRef<HTMLUListElement>(null)
  const atBottomRef = useRef(true)
  const { t, lang } = useTranslation()
  const ownKey = bytesToBase64(identity.publicKey)

  const hashes = useMemo(
    () => new Map(messages.map((e) => [e.sequence, e.entry_hash])),
    [messages],
  )

  // Follow new messages, unless the user scrolled up to read older ones.
  const followNewest = () => {
    const list = listRef.current
    if (list && atBottomRef.current) list.scrollTop = list.scrollHeight
  }
  const lastSequence = messages.at(-1)?.sequence
  useLayoutEffect(followNewest, [lastSequence])

  // The input is disabled while sending, which drops focus.
  useEffect(() => {
    if (!sending) composerRef.current?.focus()
  }, [sending])

  const track = async (action: Promise<boolean>) => {
    setSending(true)
    try {
      return await action
    } finally {
      setSending(false)
    }
  }

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    const text = draft.trim()
    if (!text || sending) return
    atBottomRef.current = true
    if (await track(send(text))) setDraft('')
  }

  const attach = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    e.target.value = ''
    if (!file) return
    atBottomRef.current = true
    await track(sendAttachment(file))
  }

  const status = historyProblem
    ? t('chatView.statusPaused')
    : !loaded
      ? t('chatView.statusLoading')
      : connection === 'live'
      ? t('chatView.statusLive')
      : t('chatView.statusReconnecting')

  return (
    <section className="chat-view">
      <header className="chat-header">
        <h2 className="chat-title">{chatId}</h2>
        <span className={`chat-status ${loaded && !historyProblem && connection === 'live' ? 'live' : ''}`} role="status">
          {status}
        </span>
        <ChatVerifyBar chatId={chatId} />
      </header>

      <ContentKeyPanel contentKey={contentKey} onGenerate={generate} onSetFromBase64={setFromBase64} />

      <ul
        className="message-list"
        ref={listRef}
        onScroll={(e) => {
          const el = e.currentTarget
          atBottomRef.current =
            el.scrollHeight - el.scrollTop - el.clientHeight < STICK_TO_BOTTOM_PX
        }}
        // Decrypted media changes the height of the list once it loads.
        onLoadCapture={followNewest}
        onLoadedMetadataCapture={followNewest}
      >
        {hasEarlier && (
          <li className="load-earlier">
            <button type="button" onClick={() => void loadEarlier()}>
              {t('chatView.loadEarlier')}
            </button>
          </li>
        )}
        {loaded && messages.length === 0 && <li className="no-messages">{t('chatView.empty')}</li>}
        {messages.map((entry) => {
          const { message } = entry
          return (
            <li key={entry.sequence} className={message.public_key === ownKey ? 'message mine' : 'message'}>
              <span className="message-meta">
                <span className="sender">{message.sender_id}</span>
                <code className="fingerprint" title={message.public_key}>
                  {fingerprint(message.public_key)}
                </code>
                <time dateTime={message.timestamp}>
                  {new Date(message.timestamp).toLocaleString(lang, {
                    dateStyle: 'short',
                    timeStyle: 'short',
                  })}
                </time>
                <span title={t(message.encrypted ? 'chatView.encrypted' : 'chatView.notEncrypted')}>
                  {message.encrypted ? '🔒' : '🔓'}
                </span>
              </span>
              {isMedia(message.content_type) ? (
                <MediaMessage entry={entry} contentKey={contentKey} />
              ) : (
                <TextMessage entry={entry} contentKey={contentKey} />
              )}
              <MessageVerify
                chatId={chatId}
                entry={entry}
                prevHash={hashes.get(entry.sequence - 1) ?? null}
                seenHash={hashes.get(message.seen?.sequence ?? -1) ?? null}
              />
            </li>
          )
        })}
      </ul>

      {historyProblem && <HistoryAlert problem={historyProblem} onAccept={acceptHistory} />}
      {error && (
        <p className="chat-error" role="alert">
          {error}
        </p>
      )}

      <form className="composer" onSubmit={submit}>
        <input
          ref={composerRef}
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          placeholder={t('chatView.composerPlaceholder')}
          aria-label={t('chatView.composerPlaceholder')}
          disabled={sending || historyProblem !== null}
          autoFocus
        />
        <button
          type="button"
          disabled={!contentKey || sending || historyProblem !== null}
          title={contentKey ? t('chatView.attachTitleReady') : t('chatView.attachTitleNoKey')}
          onClick={() => fileInputRef.current?.click()}
        >
          {t('chatView.attach')}
        </button>
        <button type="submit" className="primary" disabled={sending || historyProblem !== null || draft.trim() === ''}>
          {sending ? t('chatView.sending') : t('chatView.send')}
        </button>
        <input
          ref={fileInputRef}
          type="file"
          accept="image/*,video/*"
          onChange={(e) => void attach(e)}
          hidden
        />
      </form>
      {!contentKey && <p className="hint">{t('chatView.unencryptedHint')}</p>}
    </section>
  )
}

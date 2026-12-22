import { useState } from 'react'
import { ChatView } from './chat/ChatView'
import { ChatList } from './chats/ChatList'
import { useChatList } from './chats/useChatList'
import { bytesToBase64 } from './crypto/base64'
import { fingerprint } from './identity/fingerprint'
import { IdentityGate } from './identity/IdentityGate'
import { useIdentity } from './identity/useIdentity'
import { LanguageSwitcher } from './i18n/LanguageSwitcher'
import { useTranslation } from './i18n/LanguageContext'
import './App.css'

function App() {
  const { identity, createIdentity, resetIdentity } = useIdentity()
  const { chatIds, join, leave } = useChatList()
  const [activeChatId, setActiveChatId] = useState<string | null>(null)
  const { t } = useTranslation()

  if (!identity) {
    return (
      <>
        <div className="topbar topbar-gate">
          <LanguageSwitcher />
        </div>
        <IdentityGate onCreate={createIdentity} />
      </>
    )
  }

  const openChat = (chatId: string) => {
    join(chatId)
    setActiveChatId(chatId)
  }

  const leaveChat = (chatId: string) => {
    leave(chatId)
    if (activeChatId === chatId) setActiveChatId(null)
  }

  const publicKey = bytesToBase64(identity.publicKey)

  const confirmReset = () => {
    if (window.confirm(t('app.confirmReset'))) resetIdentity()
  }

  return (
    <div className="app">
      <header className="topbar">
        <span className="identity-badge">
          {identity.senderId}{' '}
          <code className="fingerprint" title={t('app.yourKey')}>
            {fingerprint(publicKey)}
          </code>
        </span>
        <span className="topbar-actions">
          <LanguageSwitcher />
          <button type="button" onClick={confirmReset}>
            {t('app.resetIdentity')}
          </button>
        </span>
      </header>

      <div className="app-body">
        <ChatList
          chatIds={chatIds}
          activeChatId={activeChatId}
          onSelect={setActiveChatId}
          onJoin={openChat}
          onLeave={leaveChat}
        />
        {activeChatId ? (
          <ChatView key={activeChatId} chatId={activeChatId} identity={identity} />
        ) : (
          <p className="select-prompt">{t('chatList.selectPrompt')}</p>
        )}
      </div>
    </div>
  )
}

export default App

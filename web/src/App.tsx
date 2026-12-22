import { useState } from 'react'
import { ChatView } from './chat/ChatView'
import { ChatList } from './chats/ChatList'
import { useChatList } from './chats/useChatList'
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

  return (
    <div className="app">
      <header className="topbar">
        <span className="identity-badge">{identity.senderId}</span>
        <span className="topbar-actions">
          <LanguageSwitcher />
          <button type="button" onClick={resetIdentity}>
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
          <p className="chat-list-empty">{t('chatList.selectPrompt')}</p>
        )}
      </div>
    </div>
  )
}

export default App

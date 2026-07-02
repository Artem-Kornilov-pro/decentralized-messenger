import { useState } from 'react'
import { ChatView } from './chat/ChatView'
import { ChatList } from './chats/ChatList'
import { useChatList } from './chats/useChatList'
import { IdentityGate } from './identity/IdentityGate'
import { useIdentity } from './identity/useIdentity'
import './App.css'

function App() {
  const { identity, createIdentity, resetIdentity } = useIdentity()
  const { chatIds, join, leave } = useChatList()
  const [activeChatId, setActiveChatId] = useState<string | null>(null)

  if (!identity) {
    return <IdentityGate onCreate={createIdentity} />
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
        <span>
          {identity.senderId} <button type="button" onClick={resetIdentity}>reset identity</button>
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
          <p className="chat-list-empty">Select a chat, or join a new one.</p>
        )}
      </div>
    </div>
  )
}

export default App

import { useState } from 'react'

interface Props {
  chatIds: string[]
  activeChatId: string | null
  onSelect: (chatId: string) => void
  onJoin: (chatId: string) => void
  onLeave: (chatId: string) => void
}

/** Sidebar of chats the user has joined, plus a form to join (or implicitly
 * create) another by ID. Membership is a local convenience only — the server
 * has no concept of it. */
export function ChatList({ chatIds, activeChatId, onSelect, onJoin, onLeave }: Props) {
  const [draft, setDraft] = useState('')

  const submit = (e: React.FormEvent) => {
    e.preventDefault()
    const trimmed = draft.trim()
    if (!trimmed) return
    onJoin(trimmed)
    setDraft('')
  }

  return (
    <nav className="chat-list">
      <form className="join-chat" onSubmit={submit}>
        <input
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          placeholder="chat ID (anything you and the other side agree on)"
        />
        <button type="submit" disabled={draft.trim() === ''}>
          Join
        </button>
      </form>

      {chatIds.length === 0 ? (
        <p className="chat-list-empty">No chats yet — join one above.</p>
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
                title="Remove from this list (does not delete the chat)"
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

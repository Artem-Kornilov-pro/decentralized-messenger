import { useEffect, useState } from 'react'
import { ChatView } from './chat/ChatView'
import { loadContentKey, saveContentKey } from './chat/contentKey'
import { ChatList } from './chats/ChatList'
import { InviteCard } from './chats/InviteCard'
import { newPrivateChatId, takeInvite, type Invite } from './chats/invite'
import { useChatList } from './chats/useChatList'
import { loadContacts, saveContacts } from './contacts/contacts'
import { generateContentKey } from './crypto/aesgcm'
import { bytesToBase64 } from './crypto/base64'
import { createBackup, openBackup } from './identity/backup'
import { fingerprint } from './identity/fingerprint'
import { IdentityGate } from './identity/IdentityGate'
import { IdentityPanel } from './identity/IdentityPanel'
import { RestoreForm } from './identity/RestoreForm'
import { useIdentity } from './identity/useIdentity'
import { LanguageSwitcher } from './i18n/LanguageSwitcher'
import { useTranslation } from './i18n/LanguageContext'
import './App.css'

interface Props {
  /** The invitation in the URL this page was opened with. */
  initialInvite?: Invite | 'damaged' | null
}

function sameBytes(a: Uint8Array, b: Uint8Array): boolean {
  return a.length === b.length && a.every((byte, i) => byte === b[i])
}

function App({ initialInvite = null }: Props) {
  const { identity, createIdentity, restoreIdentity, resetIdentity } = useIdentity()
  const { chatIds, join, leave } = useChatList()
  const [activeChatId, setActiveChatId] = useState<string | null>(null)
  // Remounts the chat when an invitation changes the key of the open one.
  const [opened, setOpened] = useState(0)
  const [invite, setInvite] = useState(initialInvite)
  const [showIdentity, setShowIdentity] = useState(false)
  const { t } = useTranslation()

  // A link pasted into a tab that already shows the app only changes the hash.
  useEffect(() => {
    const onHashChange = () => {
      const next = takeInvite()
      if (next) setInvite(next)
    }
    window.addEventListener('hashchange', onHashChange)
    return () => window.removeEventListener('hashchange', onHashChange)
  }, [])

  if (!identity) {
    const restore = async (file: string, passphrase: string) => {
      const backup = await openBackup(file, passphrase)
      saveContacts({ ...loadContacts(), ...backup.contacts })
      for (const { id, key } of backup.chats.toReversed()) {
        if (key) saveContentKey(id, key)
        join(id)
      }
      restoreIdentity(backup.identity)
    }
    return (
      <>
        <div className="topbar topbar-gate">
          <LanguageSwitcher />
        </div>
        <div className="identity-gate">
          {invite && invite !== 'damaged' && (
            <p className="card">
              {t('invite.waiting')} <strong>{invite.chatId}</strong>
            </p>
          )}
          <IdentityGate onCreate={createIdentity} />
          <RestoreForm onRestore={restore} />
        </div>
      </>
    )
  }

  const openChat = (chatId: string) => {
    join(chatId)
    setActiveChatId(chatId)
    setOpened((n) => n + 1)
  }

  const createPrivateChat = (name: string) => {
    const chatId = newPrivateChatId(name)
    saveContentKey(chatId, generateContentKey())
    openChat(chatId)
  }

  const leaveChat = (chatId: string) => {
    leave(chatId)
    if (activeChatId === chatId) setActiveChatId(null)
  }

  const acceptInvite = ({ chatId, key }: Invite) => {
    if (key) saveContentKey(chatId, key)
    setInvite(null)
    openChat(chatId)
  }

  const invitedKey = invite && invite !== 'damaged' ? invite.key : null
  const currentKey = invite && invite !== 'damaged' ? loadContentKey(invite.chatId) : null
  const replacesKey = !!invitedKey && !!currentKey && !sameBytes(invitedKey, currentKey)

  const backUp = (passphrase: string) =>
    createBackup(
      {
        identity,
        chats: chatIds.map((id) => ({ id, key: loadContentKey(id) })),
        contacts: loadContacts(),
      },
      passphrase,
    )

  const confirmReset = () => {
    if (window.confirm(t('app.confirmReset'))) {
      setShowIdentity(false)
      resetIdentity()
    }
  }

  return (
    <div className="app">
      <header className="topbar">
        <span className="identity-badge">
          {identity.senderId}{' '}
          <code className="fingerprint">{fingerprint(bytesToBase64(identity.publicKey))}</code>
        </span>
        <span className="topbar-actions">
          <LanguageSwitcher />
          <button
            type="button"
            aria-expanded={showIdentity}
            onClick={() => setShowIdentity((shown) => !shown)}
          >
            {t('app.identity')}
          </button>
        </span>
      </header>
      {showIdentity && <IdentityPanel identity={identity} onBackup={backUp} onReset={confirmReset} />}
      {invite && (
        <InviteCard
          invite={invite}
          replacesKey={replacesKey}
          onAccept={acceptInvite}
          onDismiss={() => setInvite(null)}
        />
      )}
      <div className="app-body">
        <ChatList
          chatIds={chatIds}
          activeChatId={activeChatId}
          onSelect={setActiveChatId}
          onJoin={openChat}
          onCreate={createPrivateChat}
          onLeave={leaveChat}
        />
        {activeChatId ? (
          <ChatView key={`${opened}:${activeChatId}`} chatId={activeChatId} identity={identity} />
        ) : (
          <p className="select-prompt">{t('chatList.selectPrompt')}</p>
        )}
      </div>
    </div>
  )
}

export default App

// Persists the list of chat IDs the user has joined in this browser. There is
// no server-side "list chats" endpoint — chats are created implicitly by the
// first message posted to them — so membership is purely a local convenience,
// not a security or sync boundary.
const STORAGE_KEY = 'messenger.chats'

export function loadChatList(): string[] {
  const raw = localStorage.getItem(STORAGE_KEY)
  if (!raw) return []
  try {
    const parsed: unknown = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    return parsed.filter((id): id is string => typeof id === 'string')
  } catch {
    return []
  }
}

export function saveChatList(chatIds: string[]): void {
  localStorage.setItem(STORAGE_KEY, JSON.stringify(chatIds))
}

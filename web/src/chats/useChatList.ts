import { useCallback, useState } from 'react'
import { loadChatList, saveChatList } from './storage'

/** Tracks the chat IDs the user has joined, most-recently-used first, and
 * persists them to localStorage. */
export function useChatList() {
  const [chatIds, setChatIds] = useState<string[]>(() => loadChatList())

  const join = useCallback((chatId: string) => {
    setChatIds((prev) => {
      const next = [chatId, ...prev.filter((id) => id !== chatId)]
      saveChatList(next)
      return next
    })
  }, [])

  const leave = useCallback((chatId: string) => {
    setChatIds((prev) => {
      const next = prev.filter((id) => id !== chatId)
      saveChatList(next)
      return next
    })
  }, [])

  return { chatIds, join, leave }
}

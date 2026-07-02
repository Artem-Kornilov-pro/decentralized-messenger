// @vitest-environment jsdom
import { act, renderHook } from '@testing-library/react'
import { beforeEach, describe, expect, it } from 'vitest'
import { useChatList } from './useChatList'
import { loadChatList } from './storage'

beforeEach(() => {
  localStorage.clear()
})

describe('useChatList', () => {
  it('starts from whatever is already in localStorage', () => {
    localStorage.setItem('messenger.chats', JSON.stringify(['demo']))
    const { result } = renderHook(() => useChatList())
    expect(result.current.chatIds).toEqual(['demo'])
  })

  it('adds a joined chat to the front and persists it', () => {
    const { result } = renderHook(() => useChatList())

    act(() => result.current.join('demo'))

    expect(result.current.chatIds).toEqual(['demo'])
    expect(loadChatList()).toEqual(['demo'])
  })

  it('moves a re-joined chat to the front instead of duplicating it', () => {
    const { result } = renderHook(() => useChatList())

    act(() => result.current.join('a'))
    act(() => result.current.join('b'))
    act(() => result.current.join('a'))

    expect(result.current.chatIds).toEqual(['a', 'b'])
  })

  it('removes a chat and persists the removal', () => {
    const { result } = renderHook(() => useChatList())
    act(() => result.current.join('a'))
    act(() => result.current.join('b'))

    act(() => result.current.leave('a'))

    expect(result.current.chatIds).toEqual(['b'])
    expect(loadChatList()).toEqual(['b'])
  })
})

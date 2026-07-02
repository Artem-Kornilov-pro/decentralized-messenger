// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from 'vitest'
import { loadChatList, saveChatList } from './storage'

beforeEach(() => {
  localStorage.clear()
})

describe('chat list storage', () => {
  it('returns an empty list when nothing is stored', () => {
    expect(loadChatList()).toEqual([])
  })

  it('round-trips a chat list through localStorage', () => {
    saveChatList(['demo', 'other'])
    expect(loadChatList()).toEqual(['demo', 'other'])
  })

  it('returns an empty list for malformed stored data instead of throwing', () => {
    localStorage.setItem('messenger.chats', '{not json')
    expect(loadChatList()).toEqual([])
  })

  it('returns an empty list when the stored value is not an array', () => {
    localStorage.setItem('messenger.chats', JSON.stringify({ foo: 'bar' }))
    expect(loadChatList()).toEqual([])
  })

  it('drops non-string entries', () => {
    localStorage.setItem('messenger.chats', JSON.stringify(['demo', 42, null]))
    expect(loadChatList()).toEqual(['demo'])
  })
})

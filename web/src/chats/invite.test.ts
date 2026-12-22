// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest'
import { buildInviteLink, newPrivateChatId, parseInvite, takeInvite } from './invite'

const key = Uint8Array.from({ length: 32 }, (_, i) => 255 - i) // needs - and _ in base64url

describe('invite links', () => {
  it.each([
    { chatId: 'weekend hike & #1/привет', key },
    { chatId: 'plain', key: null },
  ])('round-trip $chatId', (invite) => {
    const link = buildInviteLink('https://example.org/', invite)
    const { origin, pathname, search, hash } = new URL(link)
    expect(origin + pathname + search).toBe('https://example.org/')
    expect(hash).not.toMatch(/[+/=]{2}/)
    expect(parseInvite(hash)).toEqual(invite)
  })

  it('ignores fragments that are not invitations', () => {
    expect(parseInvite('')).toBeNull()
    expect(parseInvite('#section')).toBeNull()
  })

  it.each(['#chat=', '#chat=%20', '#chat=a&key=', '#chat=a&key=abcd', '#chat=a&key=!', `#chat=${'x'.repeat(201)}`])(
    'reports a damaged link: %s',
    (hash) => {
      expect(parseInvite(hash)).toBe('damaged')
    },
  )
})

describe('takeInvite', () => {
  afterEach(() => window.history.replaceState(null, '', '/'))

  it('removes the key from the address bar', () => {
    window.history.replaceState(null, '', '/app?x=1#chat=a')
    expect(takeInvite()).toEqual({ chatId: 'a', key: null })
    expect(window.location.href).toMatch(/\/app\?x=1$/)
    expect(takeInvite()).toBeNull()
  })
})

describe('newPrivateChatId', () => {
  it('keeps the name and adds an unguessable part', () => {
    expect(newPrivateChatId(' hike ')).toMatch(/^hike-[0-9a-f]{16}$/)
    expect(newPrivateChatId('')).toMatch(/^chat-[0-9a-f]{16}$/)
    expect(newPrivateChatId('a')).not.toBe(newPrivateChatId('a'))
  })
})

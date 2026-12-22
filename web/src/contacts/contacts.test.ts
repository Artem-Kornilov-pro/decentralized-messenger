// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from 'vitest'
import type { LogEntry } from '../api/types'
import {
  loadContacts,
  nameSkeleton,
  rememberSenders,
  saveContacts,
  senderStatus,
  type Contacts,
} from './contacts'

const own = { key: 'own-key', name: 'me' }
const from = (public_key: string, sender_id: string) =>
  ({ message: { public_key, sender_id } }) as LogEntry

beforeEach(() => localStorage.clear())

describe('nameSkeleton', () => {
  it.each([
    ['Alice', 'alice'],
    [' alice  smith ', 'Alice Smith'],
    ['аliсе', 'alice'], // Cyrillic а, с and е
    ['al\u200bice', 'alice'], // zero-width space
    ['ａｌｉｃｅ', 'alice'], // full-width letters
  ])('treats %j like %j', (a, b) => {
    expect(nameSkeleton(a)).toBe(nameSkeleton(b))
  })

  it('keeps different names apart', () => {
    expect(nameSkeleton('Иван')).not.toBe(nameSkeleton('Ивана'))
  })
})

describe('rememberSenders', () => {
  it('records each key once, under the first name it used, and never the own key', () => {
    const contacts = rememberSenders({}, [from('a', 'alice'), from('a', 'al'), from('own-key', 'me')], 'own-key')
    expect(contacts).toEqual({ a: { name: 'alice', trusted: false } })
    expect(rememberSenders(contacts, [from('a', 'x')], 'own-key')).toBe(contacts)
  })
})

describe('senderStatus', () => {
  const contacts: Contacts = {
    a: { name: 'alice', trusted: false },
    b: { name: 'bob', trusted: false },
    'real-bob': { name: 'bob', trusted: true },
  }

  it.each([
    ['own-key', 'me', 'self'],
    ['a', 'alice', 'known'],
    ['new', 'carol', 'known'],
    ['new', 'Alice', 'impostor'], // the name was taken first by another key
    ['new', 'me', 'impostor'], // pretends to be the user
    ['a', 'bob', 'impostor'], // a known key changes its name to somebody else's
    ['real-bob', 'bob', 'trusted'],
    ['b', 'bob', 'impostor'], // seen first, but the user confirmed another key
    ['real-bob', 'alice', 'impostor'],
  ])('%s writing as %s is %s', (key, name, status) => {
    expect(senderStatus(contacts, own, key, name)).toBe(status)
  })

  it('accepts two confirmed people with the same name', () => {
    const two = { a: { name: 'alex', trusted: true }, b: { name: 'alex', trusted: true } }
    expect(senderStatus(two, own, 'a', 'alex')).toBe('trusted')
    expect(senderStatus(two, own, 'b', 'alex')).toBe('trusted')
  })
})

describe('storage', () => {
  it('round-trips and ignores malformed data', () => {
    const contacts = { a: { name: 'alice', trusted: true } }
    saveContacts(contacts)
    expect(loadContacts()).toEqual(contacts)
    localStorage.setItem('messenger.contacts', '{"a":{"name":1},"b":null}')
    expect(loadContacts()).toEqual({})
    localStorage.setItem('messenger.contacts', '{')
    expect(loadContacts()).toEqual({})
  })
})

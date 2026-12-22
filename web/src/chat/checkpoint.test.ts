// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from 'vitest'
import { loadCheckpoint, saveCheckpoint } from './checkpoint'

beforeEach(() => localStorage.clear())

describe('checkpoint', () => {
  it('is kept separately for every chat', () => {
    saveCheckpoint('a', { sequence: 3, entry_hash: 'x' })
    expect(loadCheckpoint('a')).toEqual({ sequence: 3, entry_hash: 'x' })
    expect(loadCheckpoint('b')).toBeNull()
  })

  it('can be cleared', () => {
    saveCheckpoint('a', { sequence: 3, entry_hash: 'x' })
    saveCheckpoint('a', null)
    expect(loadCheckpoint('a')).toBeNull()
  })

  it.each(['{', 'null', '{"sequence":"1","entry_hash":"x"}', '{"sequence":1}'])(
    'ignores a malformed value: %s',
    (raw) => {
      localStorage.setItem('messenger.lastRead.a', raw)
      expect(loadCheckpoint('a')).toBeNull()
    },
  )
})

// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { LogEntry } from '../api/types'
import { decrypt } from '../crypto/aesgcm'
import { TextMessage } from './TextMessage'

vi.mock('../crypto/aesgcm', () => ({ decrypt: vi.fn() }))

const key = new Uint8Array(32)

function entry(text: string, encrypted: boolean): LogEntry {
  return { sequence: 0, message: { content: btoa(text), encrypted } } as LogEntry
}

beforeEach(() => {
  vi.mocked(decrypt).mockReset()
})

describe('TextMessage', () => {
  it('shows plain text without decrypting it', async () => {
    render(<TextMessage entry={entry('hello', false)} contentKey={key} />)
    expect(await screen.findByText('hello')).toBeInTheDocument()
    expect(decrypt).not.toHaveBeenCalled()
  })

  it('decrypts encrypted text', async () => {
    vi.mocked(decrypt).mockResolvedValue(new TextEncoder().encode('secret'))
    render(<TextMessage entry={entry('ciphertext', true)} contentKey={key} />)
    expect(await screen.findByText('secret')).toBeInTheDocument()
  })

  it('asks for a key when there is none', async () => {
    render(<TextMessage entry={entry('ciphertext', true)} contentKey={null} />)
    expect(await screen.findByText(/set the encryption key/i)).toBeInTheDocument()
  })

  it('says so when the key does not fit', async () => {
    vi.mocked(decrypt).mockRejectedValue(new Error('bad tag'))
    render(<TextMessage entry={entry('ciphertext', true)} contentKey={key} />)
    expect(await screen.findByText(/different key/i)).toBeInTheDocument()
  })
})

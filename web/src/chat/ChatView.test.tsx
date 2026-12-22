// @vitest-environment jsdom
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ChatView } from './ChatView'
import { useChat } from './useChat'
import { useContentKey } from './useContentKey'
import type { LogEntry } from '../api/types'
import type { Identity } from '../identity/types'

vi.mock('./useChat', () => ({
  useChat: vi.fn(),
}))
vi.mock('./useContentKey', () => ({
  useContentKey: vi.fn(),
}))
vi.mock('./MediaMessage', () => ({
  MediaMessage: () => <div data-testid="media-message" />,
}))
vi.mock('./MessageVerify', () => ({
  MessageVerify: () => <div data-testid="message-verify" />,
}))
vi.mock('./ChatVerifyBar', () => ({
  ChatVerifyBar: () => <div data-testid="chat-verify-bar" />,
}))

const identity: Identity = {
  senderId: 'alice',
  publicKey: new Uint8Array(32).fill(1),
  secretKey: new Uint8Array(),
}

const ownKey = btoa(String.fromCharCode(...identity.publicKey))

function entry(senderId: string, text: string, sequence = 0, publicKey = ownKey): LogEntry {
  return {
    sequence,
    message: {
      schema_version: 1,
      message_id: 'id',
      chat_id: 'c1',
      sender_id: senderId,
      content: btoa(text),
      content_type: 'text/plain',
      encrypted: false,
      timestamp: '2026-01-01T00:00:00Z',
      public_key: publicKey,
      signature: 'c2ln',
    },
    prev_hash: '',
    entry_hash: 'hash',
  }
}

function mockUseChat(overrides: Partial<ReturnType<typeof useChat>> = {}) {
  vi.mocked(useChat).mockReturnValue({
    messages: [],
    loaded: true,
    connection: 'live',
    error: null,
    historyProblem: null,
    acceptHistory: vi.fn(),
    hasEarlier: false,
    loadEarlier: vi.fn(),
    send: vi.fn().mockResolvedValue(true),
    sendAttachment: vi.fn().mockResolvedValue(true),
    ...overrides,
  })
}

function mockUseContentKey(overrides: Partial<ReturnType<typeof useContentKey>> = {}) {
  vi.mocked(useContentKey).mockReturnValue({
    contentKey: null,
    generate: vi.fn(),
    setFromBase64: vi.fn(),
    clear: vi.fn(),
    ...overrides,
  })
}

beforeEach(() => {
  localStorage.clear()
  vi.mocked(useChat).mockReset()
  mockUseContentKey()
})

describe('ChatView', () => {
  it('warns about a second key using a known name until the user confirms it', async () => {
    mockUseChat({ messages: [entry('bob', 'hi', 0, 'key-1'), entry('Bob', 'pay me', 1, 'key-2')] })
    render(<ChatView chatId="c1" identity={identity} />)
    const [real, fake] = screen.getAllByRole('listitem')
    expect(real).not.toHaveTextContent('not the person')
    expect(fake).toHaveTextContent('not the person you know by this name')

    await userEvent.click(within(fake).getByTitle('Show the full key'))
    await userEvent.click(screen.getByRole('button', { name: 'The keys match' }))
    expect(fake).toHaveTextContent('✓ contact')
    expect(real).toHaveTextContent('not the person you know by this name')
  })

  it('stops the user from writing while the history is disputed', async () => {
    const acceptHistory = vi.fn()
    mockUseChat({ historyProblem: 'missing', acceptHistory })
    render(<ChatView chatId="c1" identity={identity} />)
    expect(screen.getByRole('alert')).toHaveTextContent(/no longer has messages/)
    expect(screen.getByRole('status')).toHaveTextContent('Paused')
    expect(screen.getByPlaceholderText('Type a message')).toBeDisabled()
    await userEvent.click(screen.getByRole('button', { name: /continue with the server/i }))
    expect(acceptHistory).toHaveBeenCalledTimes(1)
  })

  it('shows whether the chat is loading, live or reconnecting', () => {
    mockUseChat({ loaded: false, connection: 'connecting' })
    const { rerender } = render(<ChatView chatId="c1" identity={identity} />)
    expect(screen.getByRole('status')).toHaveTextContent(/loading history/i)

    mockUseChat()
    rerender(<ChatView chatId="c1" identity={identity} />)
    expect(screen.getByRole('status')).toHaveTextContent('Live')

    mockUseChat({ connection: 'reconnecting' })
    rerender(<ChatView chatId="c1" identity={identity} />)
    expect(screen.getByRole('status')).toHaveTextContent(/reconnecting/i)
  })

  it('offers earlier messages only when there are some', async () => {
    const loadEarlier = vi.fn()
    mockUseChat({ messages: [entry('alice', 'hi', 9)], hasEarlier: true, loadEarlier })
    const { rerender } = render(<ChatView chatId="c1" identity={identity} />)
    await userEvent.click(screen.getByRole('button', { name: /load earlier/i }))
    expect(loadEarlier).toHaveBeenCalledTimes(1)

    mockUseChat({ messages: [entry('alice', 'hi', 0)] })
    rerender(<ChatView chatId="c1" identity={identity} />)
    expect(screen.queryByRole('button', { name: /load earlier/i })).not.toBeInTheDocument()
  })

  it('renders an error message when present', () => {
    mockUseChat({ error: 'boom' })
    render(<ChatView chatId="c1" identity={identity} />)

    expect(screen.getByText(/boom/)).toBeInTheDocument()
  })

  it('recognises own messages by key, not by name', async () => {
    mockUseChat({
      messages: [entry('alice', 'really me', 0), entry('alice', 'impostor', 1, 'b3RoZXIta2V5')],
    })
    render(<ChatView chatId="c1" identity={identity} />)

    expect((await screen.findByText('really me')).closest('li')).toHaveClass('mine')
    expect((await screen.findByText('impostor')).closest('li')).not.toHaveClass('mine')
    expect(screen.getByText('0101-0101-0101')).toBeInTheDocument()
  })

  it('shows a placeholder instead of throwing on unreadable content', async () => {
    const bad = entry('alice', 'irrelevant', 0)
    bad.message.content = 'not-valid-base64!!'
    mockUseChat({ messages: [bad] })

    render(<ChatView chatId="c1" identity={identity} />)
    expect(await screen.findByText('(unreadable)')).toBeInTheDocument()
  })

  it('keeps the draft when sending fails', async () => {
    mockUseChat({ send: vi.fn().mockResolvedValue(false) })
    render(<ChatView chatId="c1" identity={identity} />)
    const input = screen.getByPlaceholderText('Type a message')
    await userEvent.type(input, 'important')
    await userEvent.click(screen.getByRole('button', { name: /send/i }))
    expect(input).toHaveValue('important')
  })

  it('sends the trimmed draft and clears the input on submit', async () => {
    const send = vi.fn().mockResolvedValue(true)
    mockUseChat({ send })
    render(<ChatView chatId="c1" identity={identity} />)

    const input = screen.getByPlaceholderText('Type a message')
    await userEvent.type(input, '  hello world  ')
    await userEvent.click(screen.getByRole('button', { name: /send/i }))

    expect(send).toHaveBeenCalledWith('hello world')
    expect(input).toHaveValue('')
  })

  it('disables Send until there is a non-blank draft', async () => {
    mockUseChat()
    render(<ChatView chatId="c1" identity={identity} />)

    const sendButton = screen.getByRole('button', { name: /send/i })
    expect(sendButton).toBeDisabled()

    await userEvent.type(screen.getByPlaceholderText('Type a message'), 'hi')
    expect(sendButton).toBeEnabled()
  })

  it('disables Attach when there is no content key', () => {
    mockUseChat()
    mockUseContentKey({ contentKey: null })
    render(<ChatView chatId="c1" identity={identity} />)

    expect(screen.getByRole('button', { name: /attach/i })).toBeDisabled()
  })

  it('sends a selected file via sendAttachment when a content key is set', async () => {
    const sendAttachment = vi.fn().mockResolvedValue(true)
    const contentKey = new Uint8Array(32).fill(1)
    mockUseChat({ sendAttachment })
    mockUseContentKey({ contentKey })
    const { container } = render(<ChatView chatId="c1" identity={identity} />)

    expect(screen.getByRole('button', { name: /attach/i })).toBeEnabled()
    const fileInput = container.querySelector('input[type="file"]') as HTMLInputElement
    const file = new File([new Uint8Array([1, 2, 3])], 'cat.jpg', { type: 'image/jpeg' })

    await userEvent.upload(fileInput, file)

    expect(sendAttachment).toHaveBeenCalledWith(file)
  })

  it('renders media entries via MediaMessage instead of the decoded-text span', () => {
    const photo = entry('alice', 'irrelevant', 0)
    photo.message.content_type = 'image/jpeg'
    mockUseChat({ messages: [photo] })

    render(<ChatView chatId="c1" identity={identity} />)

    expect(screen.getByTestId('media-message')).toBeInTheDocument()
  })
})

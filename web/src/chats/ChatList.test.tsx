// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { ChatList } from './ChatList'

describe('ChatList', () => {
  it('shows a placeholder when there are no chats yet', () => {
    render(
      <ChatList chatIds={[]} activeChatId={null} onSelect={vi.fn()} onJoin={vi.fn()} onCreate={vi.fn()} onLeave={vi.fn()} />,
    )
    expect(screen.getByText(/no chats yet/i)).toBeInTheDocument()
  })

  it('lists chats and marks the active one', () => {
    render(
      <ChatList
        chatIds={['a', 'b']}
        activeChatId="b"
        onSelect={vi.fn()}
        onJoin={vi.fn()} onCreate={vi.fn()}
        onLeave={vi.fn()}
      />,
    )
    expect(screen.getByText('a').closest('li')).not.toHaveClass('active')
    expect(screen.getByText('b').closest('li')).toHaveClass('active')
  })

  it('selects a chat on click', async () => {
    const onSelect = vi.fn()
    render(
      <ChatList
        chatIds={['a', 'b']}
        activeChatId={null}
        onSelect={onSelect}
        onJoin={vi.fn()} onCreate={vi.fn()}
        onLeave={vi.fn()}
      />,
    )
    await userEvent.click(screen.getByText('a'))
    expect(onSelect).toHaveBeenCalledWith('a')
  })

  it('leaves a chat on the remove button', async () => {
    const onLeave = vi.fn()
    render(
      <ChatList
        chatIds={['a']}
        activeChatId={null}
        onSelect={vi.fn()}
        onJoin={vi.fn()} onCreate={vi.fn()}
        onLeave={onLeave}
      />,
    )
    await userEvent.click(screen.getByTitle(/remove from this list/i))
    expect(onLeave).toHaveBeenCalledWith('a')
  })

  it('joins the trimmed chat ID from the form and clears it', async () => {
    const onJoin = vi.fn()
    render(
      <ChatList chatIds={[]} activeChatId={null} onSelect={vi.fn()} onJoin={onJoin} onCreate={vi.fn()} onLeave={vi.fn()} />,
    )
    const input = screen.getByPlaceholderText(/chat id/i)
    await userEvent.type(input, '  demo  ')
    await userEvent.click(screen.getByRole('button', { name: /join/i }))

    expect(onJoin).toHaveBeenCalledWith('demo')
    expect(input).toHaveValue('')
  })

  it('disables Join until there is a non-blank draft', () => {
    render(
      <ChatList chatIds={[]} activeChatId={null} onSelect={vi.fn()} onJoin={vi.fn()} onCreate={vi.fn()} onLeave={vi.fn()} />,
    )
    expect(screen.getByRole('button', { name: /join/i })).toBeDisabled()
  })
})

// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { ChatVerifyBar } from './ChatVerifyBar'
import { verifyChat } from './verifyChat'

vi.mock('./verifyChat', () => ({ verifyChat: vi.fn() }))

async function check() {
  render(<ChatVerifyBar chatId="demo" />)
  await userEvent.click(screen.getByRole('button', { name: /verify whole chat/i }))
}

describe('ChatVerifyBar', () => {
  it('reports how many messages were checked', async () => {
    vi.mocked(verifyChat).mockResolvedValue({ valid: true, entries: 12 })
    await check()
    expect(await screen.findByText(/all 12 messages are authentic/)).toBeInTheDocument()
    expect(verifyChat).toHaveBeenCalledWith('demo', null)
  })

  it('names the message that broke the check', async () => {
    vi.mocked(verifyChat).mockResolvedValue({ valid: false, sequence: 4, failure: 'chain' })
    await check()
    expect(await screen.findByRole('alert')).toHaveTextContent('message #4: breaks the hash chain')
  })

  it('shows a request error', async () => {
    vi.mocked(verifyChat).mockRejectedValue(new Error('network down'))
    await check()
    expect(await screen.findByText('network down')).toBeInTheDocument()
  })
})

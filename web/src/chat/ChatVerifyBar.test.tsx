// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ChatVerifyBar } from './ChatVerifyBar'
import { verifyChat } from '../api/client'

vi.mock('../api/client', () => ({
  verifyChat: vi.fn(),
}))

beforeEach(() => {
  vi.mocked(verifyChat).mockReset()
})

describe('ChatVerifyBar', () => {
  it('shows a valid result with the entry count', async () => {
    vi.mocked(verifyChat).mockResolvedValue({ valid: true, entries: 12 })
    render(<ChatVerifyBar chatId="demo" />)

    await userEvent.click(screen.getByRole('button', { name: /verify whole chat/i }))

    expect(await screen.findByText(/valid — 12 messages/)).toBeInTheDocument()
    expect(verifyChat).toHaveBeenCalledWith('demo')
  })

  it('shows the failure reason when the chat is invalid', async () => {
    vi.mocked(verifyChat).mockResolvedValue({
      valid: false,
      entries: 5,
      reason: 'broken chain at seq 2',
    })
    render(<ChatVerifyBar chatId="demo" />)

    await userEvent.click(screen.getByRole('button', { name: /verify whole chat/i }))

    expect(await screen.findByText(/invalid — broken chain at seq 2/)).toBeInTheDocument()
  })

  it('shows an error message when the request fails', async () => {
    vi.mocked(verifyChat).mockRejectedValue(new Error('network down'))
    render(<ChatVerifyBar chatId="demo" />)

    await userEvent.click(screen.getByRole('button', { name: /verify whole chat/i }))

    expect(await screen.findByText('network down')).toBeInTheDocument()
  })
})

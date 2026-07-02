// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { MessageVerify } from './MessageVerify'
import { ApiRequestError, fetchProof, verifyMessage } from '../api/client'

vi.mock('../api/client', async () => {
  const actual = await vi.importActual<typeof import('../api/client')>('../api/client')
  return {
    ApiRequestError: actual.ApiRequestError,
    verifyMessage: vi.fn(),
    fetchProof: vi.fn(),
  }
})

beforeEach(() => {
  vi.mocked(verifyMessage).mockReset()
  vi.mocked(fetchProof).mockReset()
})

describe('MessageVerify', () => {
  it('shows valid when the message checks out', async () => {
    vi.mocked(verifyMessage).mockResolvedValue({ sequence: 3, valid: true })
    render(<MessageVerify chatId="demo" sequence={3} />)

    await userEvent.click(screen.getByRole('button', { name: /^verify$/i }))

    expect(await screen.findByText('valid')).toBeInTheDocument()
    expect(verifyMessage).toHaveBeenCalledWith('demo', 3)
  })

  it('shows the reason when the message is invalid', async () => {
    vi.mocked(verifyMessage).mockResolvedValue({
      sequence: 3,
      valid: false,
      reason: 'bad signature',
    })
    render(<MessageVerify chatId="demo" sequence={3} />)

    await userEvent.click(screen.getByRole('button', { name: /^verify$/i }))

    expect(await screen.findByText(/invalid — bad signature/)).toBeInTheDocument()
  })

  it('shows the Merkle root once the proof resolves', async () => {
    vi.mocked(fetchProof).mockResolvedValue({
      chat_id: 'demo',
      sequence: 3,
      entry_hash: 'abc',
      snapshot_index: 0,
      merkle_root: 'deadbeef12345678',
      proof: [{ hash: 'sib', is_left: true }],
    })
    render(<MessageVerify chatId="demo" sequence={3} />)

    await userEvent.click(screen.getByRole('button', { name: /^proof$/i }))

    expect(await screen.findByText(/root deadbeef… \(1 steps\)/)).toBeInTheDocument()
  })

  it('shows a not-sealed message on 409', async () => {
    vi.mocked(fetchProof).mockRejectedValue(new ApiRequestError(409, 'not covered'))
    render(<MessageVerify chatId="demo" sequence={3} />)

    await userEvent.click(screen.getByRole('button', { name: /^proof$/i }))

    expect(await screen.findByText(/not covered by a snapshot yet/)).toBeInTheDocument()
  })
})

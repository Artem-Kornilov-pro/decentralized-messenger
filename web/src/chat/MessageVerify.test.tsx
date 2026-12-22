// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiRequestError, fetchProof } from '../api/client'
import type { InclusionProof, LogEntry } from '../api/types'
import { verifyEntry, verifyMerkleProof } from '../crypto/verify'
import { MessageVerify } from './MessageVerify'

vi.mock('../api/client', async () => {
  const actual = await vi.importActual<typeof import('../api/client')>('../api/client')
  return { ApiRequestError: actual.ApiRequestError, fetchProof: vi.fn() }
})
// The checks themselves are covered by crypto/verify.test.ts.
vi.mock('../crypto/verify', () => ({ verifyEntry: vi.fn(), verifyMerkleProof: vi.fn() }))

const entry = { sequence: 3, entry_hash: 'abc' } as LogEntry
const proof: InclusionProof = {
  chat_id: 'demo',
  sequence: 3,
  entry_hash: 'abc',
  snapshot_index: 0,
  merkle_root: 'deadbeef12345678',
  proof: [{ hash: 'sib', is_left: true }],
}

beforeEach(() => {
  vi.mocked(fetchProof).mockReset()
  vi.mocked(verifyEntry).mockReset().mockResolvedValue(null)
  vi.mocked(verifyMerkleProof).mockReset().mockResolvedValue(true)
})

async function requestProof() {
  render(<MessageVerify chatId="demo" entry={entry} prevHash="prev" seenHash="seen" />)
  await userEvent.click(screen.getByRole('button', { name: /^proof$/i }))
}

describe('MessageVerify', () => {
  it('verifies the message without being asked', async () => {
    render(<MessageVerify chatId="demo" entry={entry} prevHash="prev" seenHash="seen" />)
    expect(await screen.findByText(/verified/)).toBeInTheDocument()
    expect(verifyEntry).toHaveBeenCalledWith('demo', entry, 'prev', 'seen')
  })

  it('raises an alert for a message that fails verification', async () => {
    vi.mocked(verifyEntry).mockResolvedValue('signature')
    render(<MessageVerify chatId="demo" entry={entry} prevHash={null} seenHash={null} />)
    expect(await screen.findByRole('alert')).toHaveTextContent('invalid signature')
  })

  it('shows the snapshot root once the proof checks out locally', async () => {
    vi.mocked(fetchProof).mockResolvedValue(proof)
    await requestProof()
    expect(await screen.findByText(/snapshot deadbeef… \(1 steps\)/)).toBeInTheDocument()
    expect(verifyMerkleProof).toHaveBeenCalledWith('abc', proof.proof, proof.merkle_root)
  })

  it('rejects a proof that does not check out', async () => {
    vi.mocked(fetchProof).mockResolvedValue(proof)
    vi.mocked(verifyMerkleProof).mockResolvedValue(false)
    await requestProof()
    expect(await screen.findByText(/proof is invalid/)).toBeInTheDocument()
  })

  it('rejects a valid proof for a different message', async () => {
    vi.mocked(fetchProof).mockResolvedValue({ ...proof, entry_hash: 'other' })
    await requestProof()
    expect(await screen.findByText(/proof is invalid/)).toBeInTheDocument()
  })

  it('explains when no snapshot covers the message yet', async () => {
    vi.mocked(fetchProof).mockRejectedValue(new ApiRequestError(409, 'not covered'))
    await requestProof()
    expect(await screen.findByText(/not covered by a snapshot yet/)).toBeInTheDocument()
  })
})

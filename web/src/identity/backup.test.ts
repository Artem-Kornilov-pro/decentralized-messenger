import { describe, expect, it } from 'vitest'
import { bytesToBase64 } from '../crypto/base64'
import { BackupError, createBackup, openBackup, type BackupContents } from './backup'

const contents: BackupContents = {
  identity: {
    senderId: 'Алиса',
    publicKey: new Uint8Array(32).fill(1),
    secretKey: new Uint8Array(32).fill(2),
  },
  chats: [
    { id: 'private', key: new Uint8Array(32).fill(3) },
    { id: 'open', key: null },
  ],
  contacts: { a: { name: 'bob', trusted: true } },
}

describe('backup', () => {
  it('restores everything with the right passphrase', async () => {
    const file = await createBackup(contents, 'correct horse')
    expect(await openBackup(file, 'correct horse')).toEqual(contents)
  })

  it('reveals nothing without the passphrase', async () => {
    const file = await createBackup(contents, 'correct horse')
    expect(file).not.toContain('Алиса')
    expect(file).not.toContain(bytesToBase64(contents.identity.secretKey))
    await expect(openBackup(file, 'wrong horse')).rejects.toEqual(new BackupError('passphrase'))
  })

  it.each([
    'not json',
    '{}',
    '{"format":"decentralized-messenger-backup","version":1,"iterations":1e12,"salt":"","data":""}',
  ])('rejects a file that is not a backup: %s', async (file) => {
    await expect(openBackup(file, 'x')).rejects.toMatchObject({ reason: 'format' })
  })
})

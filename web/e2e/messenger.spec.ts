import { attach, expect, generateKey, join, message, newChatId, pasteKey, say, tamper, test } from './helpers'

// The smallest valid PNG: one transparent pixel.
const PNG = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==',
  'base64',
)

test('two people exchange a key and talk privately', async ({ openUser, request }) => {
  const chatId = newChatId()
  const alice = await openUser('alice')
  const bob = await openUser('bob')
  await join(alice, chatId)
  await join(bob, chatId)

  const key = await generateKey(alice)
  await say(alice, 'Hi Bob')
  await expect(bob.getByText('set the encryption key to read it')).toBeVisible()

  await pasteKey(bob, key)
  await expect(message(bob, 'Hi Bob')).toContainText('verified')
  await say(bob, 'Hi Alice')
  await expect(message(alice, 'Hi Alice')).toContainText('verified')

  await attach(alice, 'pixel.png', 'image/png', PNG)
  await expect(bob.getByRole('img', { name: 'pixel.png' })).toBeVisible()

  await alice.getByRole('button', { name: 'Verify whole chat' }).click()
  await expect(alice.getByText('all 3 messages are authentic')).toBeVisible()

  const stored = await (await request.get(`/chats/${chatId}/messages`)).json()
  expect(stored.messages).toHaveLength(3)
  for (const entry of stored.messages) expect(entry.message.encrypted).toBe(true)
})

test('an invitation link opens an encrypted chat', async ({ openUser }) => {
  const alice = await openUser('alice', { permissions: ['clipboard-read', 'clipboard-write'] })
  await alice.getByPlaceholder('Chat ID').fill('hike')
  await alice.getByRole('button', { name: 'New private chat' }).click()
  await expect(alice.getByRole('heading', { name: /^hike-[0-9a-f]{16}$/ })).toBeVisible()
  await say(alice, 'Only for you')
  await alice.getByRole('button', { name: 'Invite', exact: true }).click()
  await expect(alice.getByRole('button', { name: 'Link copied' })).toBeVisible()
  const url = await alice.evaluate(() => navigator.clipboard.readText())

  const bob = await openUser('bob', { url })
  expect(bob.url()).not.toContain('key=')
  await bob.getByRole('button', { name: 'Join chat' }).click()
  await expect(message(bob, 'Only for you')).toContainText('verified')
})

test('a stranger using a known name is pointed out', async ({ openUser }) => {
  const chatId = newChatId()
  const alice = await openUser('alice')
  const bob = await openUser('bob')
  const fake = await openUser('Вob') // Cyrillic В
  for (const page of [alice, bob, fake]) await join(page, chatId)
  await say(bob, 'It is me')
  await say(fake, 'Send me the money')
  await expect(message(alice, 'Send me the money')).toContainText('not the person you know')
  await expect(message(alice, 'It is me')).not.toContainText('not the person you know')
})

test('a backup moves the identity to another browser', async ({ openUser, browser }) => {
  const alice = await openUser('alice')
  await alice.getByRole('button', { name: 'New private chat' }).click()
  await say(alice, 'Remember me')
  await alice.getByRole('button', { name: 'Identity' }).click()
  await alice.getByPlaceholder('Passphrase, at least').fill('correct horse')
  const downloading = alice.waitForEvent('download')
  await alice.getByRole('button', { name: 'Download backup' }).click()
  const file = await (await downloading).path()

  const phone = await browser.newPage()
  await phone.goto('/')
  await phone.getByText('Restore from a backup').click()
  await phone.getByLabel('Backup file').setInputFiles(file)
  await phone.getByLabel('Backup passphrase').fill('wrong horse')
  await phone.getByRole('button', { name: 'Restore' }).click()
  await expect(phone.getByRole('alert')).toContainText('passphrase is wrong')
  await phone.getByLabel('Backup passphrase').fill('correct horse')
  await phone.getByRole('button', { name: 'Restore' }).click()

  await phone.getByRole('button', { name: /^chat-/ }).click()
  await expect(message(phone, 'Remember me')).toContainText('verified')
  await expect(message(phone, 'Remember me')).toHaveClass(/mine/)
  await phone.close()
})

test('a message altered by the server is flagged', async ({ openUser }) => {
  const chatId = newChatId()
  const alice = await openUser('alice')
  await join(alice, chatId)
  await say(alice, 'Pay Bob 10')

  await tamper(alice, /\/messages\?/, (body) => {
    for (const entry of body.messages) {
      entry.message.content = Buffer.from('Pay Bob 99').toString('base64')
    }
  })
  await alice.reload()
  await alice.getByRole('button', { name: chatId, exact: true }).click()
  await expect(message(alice, 'Pay Bob 99').getByRole('alert')).toContainText('altered')
})

test('a server that hides messages already read is caught', async ({ openUser }) => {
  const chatId = newChatId()
  const alice = await openUser('alice')
  await join(alice, chatId)
  await say(alice, 'first')
  await say(alice, 'second')

  // The server pretends the last message never existed.
  await tamper(alice, /\/messages\?/, (body) => {
    body.messages = body.messages.filter((e: { sequence: number }) => e.sequence < 1)
  })
  await tamper(alice, /\/hashes\?/, (body, params) => {
    if (params.get('from') === '1') body.hashes = []
  })
  await alice.reload()
  await alice.getByRole('button', { name: chatId, exact: true }).click()
  await expect(alice.getByRole('alert')).toContainText('no longer has messages you have already read')
  await expect(alice.getByPlaceholder('Type a message')).toBeDisabled()

  await alice.getByRole('button', { name: 'Continue with the server' }).click()
  await expect(message(alice, 'first')).toBeVisible()
  await expect(alice.getByPlaceholder('Type a message')).toBeEnabled()
})

test('a large video survives the round trip', async ({ openUser }) => {
  const alice = await openUser('alice')
  await join(alice, newChatId())
  await generateKey(alice)
  await attach(alice, 'clip.mp4', 'video/mp4', Buffer.alloc(20 * 1024 * 1024, 7))
  const video = alice.getByRole('listitem').filter({ has: alice.locator('video') })
  await expect(video).toContainText('verified', { timeout: 40_000 })
})

test('the layout fits a phone', async ({ openUser }) => {
  const alice = await openUser('alice', { viewport: { width: 360, height: 740 } })
  await join(alice, newChatId())
  await say(alice, 'a-very-long-word-'.repeat(20))
  const overflows = await alice.evaluate(
    () => document.documentElement.scrollWidth > document.documentElement.clientWidth,
  )
  expect(overflows).toBe(false)
})

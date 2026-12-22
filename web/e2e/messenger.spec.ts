import { attach, expect, generateKey, join, message, newChatId, pasteKey, say, test } from './helpers'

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

test('a message altered by the server is flagged', async ({ openUser }) => {
  const chatId = newChatId()
  const alice = await openUser('alice')
  await join(alice, chatId)
  await say(alice, 'Pay Bob 10')

  await alice.route('**/messages?*', async (route) => {
    const response = await route.fetch()
    const body = await response.json()
    for (const entry of body.messages) {
      entry.message.content = Buffer.from('Pay Bob 99').toString('base64')
    }
    await route.fulfill({ response, json: body })
  })
  await alice.reload()
  await alice.getByRole('button', { name: chatId, exact: true }).click()
  await expect(message(alice, 'Pay Bob 99').getByRole('alert')).toContainText('altered')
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

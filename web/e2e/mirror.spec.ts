import { expect, message, say, test } from './helpers'

// A second node that follows the one under test and keeps its own copy.
const mirrorUrl = process.env.E2E_MIRROR_URL ?? 'http://localhost:5175'
test.skip(!!process.env.E2E_BASE_URL && !process.env.E2E_MIRROR_URL, 'no mirror to test')

test('people on different nodes share a chat', async ({ openUser, request }) => {
  const alice = await openUser('alice', { permissions: ['clipboard-read', 'clipboard-write'] })
  await alice.getByRole('button', { name: 'New private chat' }).click()
  await say(alice, 'Hello from the main node')
  await alice.getByRole('button', { name: 'Invite', exact: true }).click()
  await expect(alice.getByRole('button', { name: 'Link copied' })).toBeVisible()
  const invite = new URL(await alice.evaluate(() => navigator.clipboard.readText()))

  const bob = await openUser('bob', { url: mirrorUrl + '/' + invite.hash })
  await bob.getByRole('button', { name: 'Join chat' }).click()
  await expect(message(bob, 'Hello from the main node')).toContainText('verified')

  await say(bob, 'Hello from the mirror')
  await expect(message(alice, 'Hello from the mirror')).toContainText('verified')
  await say(alice, 'Loud and clear')
  await expect(message(bob, 'Loud and clear')).toContainText('verified')

  const chatId = new URLSearchParams(invite.hash.slice(1)).get('chat')
  const [original, copy] = await Promise.all(
    ['', mirrorUrl].map(async (base) => (await request.get(`${base}/chats/${chatId}/hashes`)).json()),
  )
  expect(original.hashes).toHaveLength(3)
  expect(copy).toEqual(original)
})

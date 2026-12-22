import { test as base, expect, type BrowserContextOptions, type Page } from '@playwright/test'

interface UserOptions extends BrowserContextOptions {
  /** Address to open first, e.g. an invitation link. */
  url?: string
}

type OpenUser = (name: string, options?: UserOptions) => Promise<Page>

/** `openUser` creates a person with their own browser profile. The test fails if
 * any page logs an error, which also catches content security violations. */
export const test = base.extend<{ openUser: OpenUser }>({
  openUser: async ({ browser }, provide) => {
    const problems: string[] = []
    const pages: Page[] = []
    await provide(async (name, { url = '/', ...options } = {}) => {
      const page = await browser.newPage(options)
      pages.push(page)
      page.on('pageerror', (err) => problems.push(`${name}: ${err.message}`))
      page.on('console', (msg) => {
        // The app waits and retries when it is rate-limited, but Chrome still logs it.
        if (msg.type() === 'error' && !msg.text().includes('429')) {
          problems.push(`${name}: ${msg.text()}`)
        }
      })
      await page.goto(url)
      await page.getByPlaceholder('Display name').fill(name)
      await page.getByRole('button', { name: 'Create identity' }).click()
      return page
    })
    await Promise.all(pages.map((page) => page.close()))
    expect(problems).toEqual([])
  },
})

export { expect }

export function newChatId(): string {
  return `e2e-${crypto.randomUUID()}`
}

export async function join(page: Page, chatId: string) {
  await page.getByPlaceholder('Chat ID').fill(chatId)
  await page.getByRole('button', { name: 'Join' }).click()
  await expect(page.locator('.chat-status')).toHaveText('Live')
}

export async function say(page: Page, text: string) {
  await page.getByPlaceholder('Type a message').fill(text)
  await page.keyboard.press('Enter')
  await expect(message(page, text)).toBeVisible()
}

export function message(page: Page, text: string) {
  return page.getByRole('listitem').filter({ hasText: text })
}

/** Makes the server dishonest: `alter` changes its answers to matching requests
 * on their way to the page. */
export async function tamper(
  page: Page,
  url: RegExp,
  alter: (body: any, params: URLSearchParams) => void,
) {
  await page.route(url, async (route) => {
    const response = await route.fetch()
    if (!response.ok()) return route.fulfill({ response }) // e.g. rate-limited
    const body = await response.json()
    alter(body, new URL(route.request().url()).searchParams)
    await route.fulfill({ response, json: body })
  })
}

async function toggleKeyPanel(page: Page) {
  await page.getByText('End-to-end encryption:').click()
}

export async function generateKey(page: Page): Promise<string> {
  await toggleKeyPanel(page)
  await page.getByRole('button', { name: 'Generate new key' }).click()
  const key = await page.getByLabel('encryption key').inputValue()
  await toggleKeyPanel(page)
  return key
}

export async function pasteKey(page: Page, key: string) {
  await toggleKeyPanel(page)
  await page.getByPlaceholder('Paste a key from another participant').fill(key)
  await page.getByRole('button', { name: 'Use', exact: true }).click()
  await toggleKeyPanel(page)
}

export async function attach(page: Page, name: string, mimeType: string, buffer: Buffer) {
  await page.locator('input[type=file]').setInputFiles({ name, mimeType, buffer })
}

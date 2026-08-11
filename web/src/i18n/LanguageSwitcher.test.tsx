// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { LanguageSwitcher } from './LanguageSwitcher'
import { LanguageProvider } from './LanguageContext'

beforeEach(() => {
  localStorage.clear()
})

afterEach(() => {
  localStorage.clear()
})

describe('LanguageSwitcher', () => {
  it('defaults to English and marks it active', () => {
    render(
      <LanguageProvider>
        <LanguageSwitcher />
      </LanguageProvider>,
    )

    expect(screen.getByRole('button', { name: 'EN' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByRole('button', { name: 'RU' })).toHaveAttribute('aria-pressed', 'false')
  })

  it('switches language on click and persists the choice', async () => {
    render(
      <LanguageProvider>
        <LanguageSwitcher />
      </LanguageProvider>,
    )

    await userEvent.click(screen.getByRole('button', { name: 'RU' }))

    expect(screen.getByRole('button', { name: 'RU' })).toHaveAttribute('aria-pressed', 'true')
    expect(localStorage.getItem('dm.lang')).toBe('ru')
  })

  it('reads a persisted language choice on mount', () => {
    localStorage.setItem('dm.lang', 'ru')
    render(
      <LanguageProvider>
        <LanguageSwitcher />
      </LanguageProvider>,
    )

    expect(screen.getByRole('button', { name: 'RU' })).toHaveAttribute('aria-pressed', 'true')
  })
})

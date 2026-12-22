// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it } from 'vitest'
import { LanguageProvider, useTranslation } from './LanguageContext'

function Probe() {
  const { lang, t, setLang } = useTranslation()
  return (
    <div>
      <span data-testid="lang">{lang}</span>
      <span data-testid="join">{t('chatList.join')}</span>
      <span data-testid="invalid">{t('chatVerify.invalid', { sequence: 4, reason: 'bad signature' })}</span>
      <button type="button" onClick={() => setLang('ru')}>
        switch
      </button>
    </div>
  )
}

beforeEach(() => {
  localStorage.clear()
})

afterEach(() => {
  localStorage.clear()
})

describe('useTranslation', () => {
  it('falls back to English when used without a LanguageProvider', () => {
    render(<Probe />)
    expect(screen.getByTestId('join')).toHaveTextContent('Join')
  })

  it('substitutes interpolation variables into the template', () => {
    render(<Probe />)
    expect(screen.getByTestId('invalid')).toHaveTextContent('message #4: bad signature')
  })

  it('re-renders with translated text when the language changes', async () => {
    const { default: userEvent } = await import('@testing-library/user-event')
    render(
      <LanguageProvider>
        <Probe />
      </LanguageProvider>,
    )

    expect(screen.getByTestId('join')).toHaveTextContent('Join')
    await userEvent.click(screen.getByRole('button', { name: 'switch' }))
    expect(screen.getByTestId('join')).toHaveTextContent('Войти')
  })
})

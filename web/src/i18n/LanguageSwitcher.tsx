import { useTranslation } from './LanguageContext'
import type { Lang } from './translations'

const OPTIONS: { code: Lang; label: string }[] = [
  { code: 'en', label: 'EN' },
  { code: 'ru', label: 'RU' },
]

export function LanguageSwitcher() {
  const { lang, setLang, t } = useTranslation()

  return (
    <div className="language-switcher" role="group">
      {OPTIONS.map((opt) => (
        <button
          key={opt.code}
          type="button"
          className={opt.code === lang ? 'active' : ''}
          aria-pressed={opt.code === lang}
          title={t('lang.switchTo', { lang: opt.label })}
          onClick={() => setLang(opt.code)}
        >
          {opt.label}
        </button>
      ))}
    </div>
  )
}

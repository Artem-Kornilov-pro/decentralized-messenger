import { useTranslation } from '../i18n/LanguageContext'

/** How the server's history contradicts what this browser has already read. */
export type HistoryProblem = 'missing' | 'rewritten'

interface Props {
  problem: HistoryProblem
  onAccept: () => void
}

/** Warns that messages the user has read are gone or changed, and lets them
 * carry on with what the server has now. */
export function HistoryAlert({ problem, onAccept }: Props) {
  const { t } = useTranslation()
  return (
    <div className="history-alert" role="alert">
      <p>
        <strong>{t(`history.${problem}`)}</strong> {t('history.explain')}
      </p>
      <button type="button" onClick={onAccept}>
        {t('history.accept')}
      </button>
    </div>
  )
}

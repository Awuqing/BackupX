import { Alert } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import type { CalendarRow } from './calendar'
import { utcOffset } from './calendar'
import type { RuleComparison } from './rule-comparison'
import './rule-diff.css'

function Moment({ row, offset }: { row?: CalendarRow; offset: string }) {
  if (!row) return <>—</>
  return (
    <time dateTime={row.at} title={row.at}>
      {row.date.slice(5).replace('-', '/')} ·{' '}
      {row.at.slice(11, row.at.slice(17, 19) === '00' ? 16 : 19)}
      {utcOffset(row.at) !== offset && ' ' + utcOffset(row.at)}
    </time>
  )
}

interface Props {
  result: RuleComparison
  single: boolean
  offset: string
  review: boolean
  original: string
  proposed: string
}

export function RuleDiff({ result, single, review, original, proposed, offset }: Props) {
  const { t } = useTranslation()
  const { before, after, upcoming, limited, issues } = result
  const complete = !single && !limited
  const metrics = ['planned', 'outside', 'simultaneous', 'sameNode'] as const
  return (
    <div className="bx-rule-results" aria-live="polite">
      {limited || single ? (
        <Alert
          type="warning"
          content={t(limited ? 'calendar.partialComparison' : 'calendar.single')}
        />
      ) : null}
      <table className="bx-rule-diff" aria-label={t('calendar.comparison')}>
        <thead>
          <tr>
            <th scope="col">{t('calendar.comparison')}</th>
            <th scope="col">{t('calendar.before')}</th>
            <th scope="col">{t('calendar.after')}</th>
          </tr>
        </thead>
        <tbody>
          {review && (
            <tr>
              <th scope="row">Cron</th>
              <td>{original}</td>
              <td>{proposed}</td>
            </tr>
          )}
          <tr>
            <th scope="row">{t('calendar.first')}</th>
            <td>
              <Moment row={before.first} offset={offset} />
            </td>
            <td>
              <Moment row={after.first} offset={offset} />
            </td>
          </tr>
          {metrics.map((key) => {
            if ((key === 'simultaneous' || key === 'sameNode') && !complete) return null
            if ((key === 'outside' || key === 'sameNode') && !before[key] && !after[key])
              return null
            return (
              <tr key={key}>
                <th scope="row">{t('calendar.' + key)}</th>
                <td>{before[key]}</td>
                <td>{after[key]}</td>
              </tr>
            )
          })}
        </tbody>
      </table>
      {issues.map((issue) => (
        <Alert key={issue.code} type="warning" content={t('calendar.' + issue.code)} />
      ))}
      {!after.planned && (
        <Alert
          type="warning"
          content={t(after.outside ? 'calendar.allSkipped' : 'calendar.noTriggers')}
        />
      )}
      {!!upcoming.length && (
        <details className="bx-rule-upcoming" open={!review}>
          <summary>{t('calendar.nextFew', { total: upcoming.length })}</summary>
          {upcoming.map((row) => (
            <div key={row.at}>
              <Moment row={row} offset={offset} />
              {row.outsideWindow ? (
                <span className="bx-calendar-skipped">{t('calendar.skip')}</span>
              ) : row.simultaneous > 1 && complete ? (
                <span>{t('calendar.starts', { total: row.simultaneous })}</span>
              ) : null}
            </div>
          ))}
        </details>
      )}
    </div>
  )
}

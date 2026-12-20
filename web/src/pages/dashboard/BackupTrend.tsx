import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import type { BackupTimelinePoint } from '../../types/dashboard'
import { recordRange, summarizeTimeline } from './overview'
import './trend.css'

interface Props {
  points?: BackupTimelinePoint[]
  failed: boolean
}

const segments = [
  { key: 'success', label: 'records.statusSuccess' },
  { key: 'failed', label: 'records.statusFailed' },
  { key: 'running', label: 'records.statusRunning' },
] as const

export function BackupTrend({ points, failed }: Props) {
  const { t } = useTranslation()
  const [table, setTable] = useState(false)
  const summary = summarizeTimeline(points ?? [])
  const range = points?.length ? recordRange(points[0].date, points[points.length - 1].date) : null
  return (
    <section className="bx-panel bx-trend">
      <header className="bx-panel-heading">
        <h2>
          {t('dashboard.backupTimeline')} <span className="bx-muted">UTC</span>
        </h2>
        <button type="button" className="bx-link" onClick={() => setTable((current) => !current)}>
          {table ? t('dashboard.trendGraph') : t('dashboard.trendList')}
        </button>
      </header>
      {!points?.length || !range ? (
        <div className="bx-trend-empty">
          {failed ? t('dashboard.unavailable') : points ? t('common.noData') : t('common.loading')}
        </div>
      ) : (
        <>
          <div className="bx-trend-legend">
            {segments.map(({ key, label }) => (
              <Link key={key} to={range + '&status=' + key}>
                <i className={'bx-bar-' + key} />
                {t(label)} <span>{summary[key]}</span>
              </Link>
            ))}
          </div>
          {table ? (
            <div className="bx-trend-table">
              <table aria-label={t('dashboard.chartByDay')}>
                <thead>
                  <tr>
                    <th>{t('dashboard.date')}</th>
                    {segments.map(({ key, label }) => (
                      <th key={key}>{t(label)}</th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {points
                    .slice()
                    .reverse()
                    .map((point) => (
                      <tr key={point.date}>
                        <td>
                          <Link className="bx-link" to={recordRange(point.date)}>
                            {point.date}
                          </Link>
                        </td>
                        <td>{point.success}</td>
                        <td>{point.failed}</td>
                        <td>{point.total - point.success - point.failed}</td>
                      </tr>
                    ))}
                </tbody>
              </table>
            </div>
          ) : (
            <DayBars points={points} step={summary.step} />
          )}
          <div className="bx-trend-caption bx-muted">{t('dashboard.rangeHint')}</div>
        </>
      )}
    </section>
  )
}

function DayBars({ points, step }: { points: BackupTimelinePoint[]; step: number }) {
  const { t } = useTranslation()
  const tickCount = Math.min(points.length, 5)
  const labels = new Set(
    Array.from({ length: tickCount }, (_, index) =>
      Math.round((index * (points.length - 1)) / Math.max(1, tickCount - 1)),
    ),
  )
  return (
    <div className="bx-trend-plot" role="group" aria-label={t('dashboard.chartByDay')}>
      <div className="bx-trend-scale" aria-hidden="true">
        {[4, 3, 2, 1, 0].map((i) => (
          <div key={i}>
            <span>{step * i}</span>
          </div>
        ))}
      </div>
      <div className="bx-trend-days">
        {points.map((point, index) => {
          const amounts = { ...point, running: point.total - point.success - point.failed }
          const placement =
            index < points.length * 0.3 ? 'start' : index >= points.length * 0.7 ? 'end' : 'center'
          return (
            <Link
              key={point.date}
              to={recordRange(point.date)}
              className="bx-trend-day"
              aria-label={t('dashboard.byDay', amounts)}
            >
              <div className="bx-trend-bar" aria-hidden="true">
                {segments.map(
                  ({ key }) =>
                    amounts[key] > 0 && (
                      <span
                        key={key}
                        className={'bx-bar-' + key}
                        style={{ height: (amounts[key] / (4 * step)) * 100 + '%' }}
                      />
                    ),
                )}
                {point.total === 0 && <span className="bx-bar-empty" />}
              </div>
              {labels.has(index) && (
                <span className="bx-trend-label" aria-hidden="true">
                  {point.date.slice(5).replace('-', '/')}
                </span>
              )}
              <span aria-hidden="true" className={'bx-trend-tip is-' + placement}>
                {point.date}
                {segments.map(({ key, label }) => (
                  <span key={key}>
                    {t(label)} <span>{amounts[key]}</span>
                  </span>
                ))}
              </span>
            </Link>
          )
        })}
      </div>
    </div>
  )
}

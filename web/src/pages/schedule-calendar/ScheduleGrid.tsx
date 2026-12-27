import { useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { calendarGrid, utcOffset, type CalendarCounts, type CalendarRow } from './calendar'
import { timeRange, type TimeSelection } from './calendar-query'
import './schedule-grid.css'

interface Props {
  dates: string[]
  generatedAt: string
  timeZone: string
  rows: CalendarRow[]
  selection?: TimeSelection
  onSelect: (range?: TimeSelection) => void
}

function tone(counts: CalendarCounts) {
  if (counts.simultaneous) return 'simultaneous'
  if (counts.outside === counts.all) return 'outside'
  if (!counts.verify) return 'backup'
  return counts.backup === counts.outside ? 'verify' : 'mixed'
}

// 每行只增加一个 Tab 停靠点。左右方向键在该日的非空时段间移动。
function moveFocus(event: KeyboardEvent<HTMLButtonElement>) {
  if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return
  const periods = event.currentTarget
    .closest('tr')
    ?.querySelectorAll<HTMLButtonElement>('td button')
  if (!periods?.length) return
  event.preventDefault()
  const current = Array.from(periods).indexOf(event.currentTarget)
  const next = {
    ArrowLeft: current - 1,
    ArrowRight: current + 1,
    Home: 0,
    End: periods.length - 1,
  }[event.key]
  if (next != null) periods[next]?.focus()
}

export function ScheduleGrid({ dates, generatedAt, timeZone, rows, selection, onSelect }: Props) {
  const { t, i18n } = useTranslation()
  const wrapper = useRef<HTMLDivElement>(null)
  const [span, setSpan] = useState<TimeSelection['span']>(1)
  useLayoutEffect(() => {
    const node = wrapper.current
    if (!node || typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(([entry]) => {
      const width = entry.contentRect.width
      setSpan(width < 510 ? 4 : width < 900 ? 2 : 1)
    })
    observer.observe(node)
    return () => observer.disconnect()
  }, [])
  const days = useMemo(() => calendarGrid(dates, rows, span), [dates, rows, span])
  const hasMixed = days.some(({ periods }) =>
    periods.some((period) => period.all && tone(period) === 'mixed'),
  )
  const today = generatedAt.slice(0, 10)
  const offset = utcOffset(generatedAt)
  const weekday = new Intl.DateTimeFormat(i18n.language, { weekday: 'short', timeZone: 'UTC' })
  return (
    <div ref={wrapper} className="bx-schedule-grid">
      <table aria-label={t('calendar.grid')}>
        <thead>
          <tr>
            <th scope="col">{t('calendar.axis')}</th>
            {Array.from({ length: 24 / span }, (_, i) => (
              <th key={i} scope="col">
                {String(i * span).padStart(2, '0')}
              </th>
            ))}
            <th scope="col">{t('calendar.total')}</th>
          </tr>
        </thead>
        <tbody>
          {days.map(({ date, total, periods }) => {
            const active = date === selection?.date
            const first = periods.findIndex((p) => p.all > 0)
            return (
              <tr key={date} data-active={active}>
                <th scope="row">
                  <button
                    type="button"
                    aria-pressed={active && selection?.hour == null}
                    aria-label={t('calendar.day', { date, total })}
                    onClick={() =>
                      onSelect(active && selection?.hour == null ? undefined : { date, span: 1 })
                    }
                  >
                    <span>{date.slice(5).replace('-', '/')}</span>
                    <span>
                      {today === date
                        ? t('calendar.today')
                        : weekday.format(new Date(date + 'T12:00:00Z'))}
                    </span>
                  </button>
                </th>
                {periods.map((counts, i) => {
                  const hour = i * span
                  if (!counts.all)
                    return (
                      <td key={hour}>
                        <span className="bx-schedule-gap" />
                      </td>
                    )
                  const range = { date, hour, span }
                  const selected =
                    active &&
                    selection?.hour != null &&
                    selection.hour === hour &&
                    selection.span === span
                  const label = t('calendar.cell', { range: timeRange(range), ...counts })
                  return (
                    <td key={hour}>
                      <button
                        type="button"
                        data-tone={tone(counts)}
                        data-skipped={counts.outside > 0}
                        title={label}
                        aria-label={label}
                        aria-pressed={selected}
                        tabIndex={first === i ? 0 : -1}
                        onKeyDown={moveFocus}
                        onClick={() => onSelect(selected ? undefined : range)}
                      >
                        {counts.all > 999 ? '999+' : counts.all}
                      </button>
                    </td>
                  )
                })}
                <td>{total}</td>
              </tr>
            )
          })}
        </tbody>
      </table>
      <div className="bx-schedule-legend">
        {hasMixed && (
          <span>
            <i className="bx-calendar-swatch" data-tone="mixed" aria-hidden="true" />
            {t('calendar.mixed')}
          </span>
        )}
        <span>{t('calendar.gridHint', { hours: span })}</span>
        <span title={t('calendar.asOf', { time: generatedAt.slice(0, 19).replace('T', ' ') })}>
          Master · {timeZone}
          {offset !== timeZone ? ' (' + offset + ')' : ''}
        </span>
      </div>
    </div>
  )
}

import { Button, Select } from '@arco-design/web-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { FilterTabs } from '../../components/common/FilterTabs'
import { IconClose, IconFilter, IconLeft, IconRight } from '../../components/icons'
import type { ScheduleCalendar } from '../../types/schedule-calendar'
import { targetKey, views, type CalendarCounts } from './calendar'
import type { CalendarChange, calendarQuery } from './calendar-query'
import { targetLabel } from './calendar-labels'
import './calendar-toolbar.css'

interface Props {
  data: ScheduleCalendar
  query: ReturnType<typeof calendarQuery>
  counts: CalendarCounts
  filtered: boolean
  change: CalendarChange
  reset: () => void
}

export function CalendarToolbar({ data, query, counts, filtered, change, reset }: Props) {
  const { t } = useTranslation()
  const { offset, taskId, target, view, single } = query
  const { dates, tasks } = data
  const [expanded, setExpanded] = useState(false)
  const options = useMemo(
    () => tasks.map(({ name, id }) => ({ value: id, label: name + ' · #' + id })),
    [tasks],
  )
  const targets = useMemo(() => {
    const labels = new Map<string, string>()
    for (const task of tasks) {
      if (task.verifyEnabled) labels.set('master', 'Master')
      const key = targetKey(task, 'backup')
      labels.set(key, targetLabel(task, 'backup', t))
    }
    return Array.from(labels, ([value, label]) => ({ value, label }))
  }, [tasks, t])
  const active =
    !expanded &&
    [
      taskId && options.find((item) => item.value === taskId)?.label,
      target && targets.find((item) => item.value === target)?.label,
    ]
      .filter(Boolean)
      .join(' · ')
  const range = dates[0] + ' – ' + dates[dates.length - 1]
  const shortDate = (date: string) => date.slice(5).replace('-', '/')
  return (
    <>
      <div className="bx-calendar-toolbar">
        <div className="bx-calendar-weeks">
          <Button
            icon={<IconLeft />}
            aria-label={t('calendar.prev')}
            title={t('calendar.prev')}
            disabled={!offset}
            onClick={() => change({ offset: offset - 7 })}
          />
          <span aria-live="polite" title={range}>
            <span className="bx-calendar-year">{dates[0].slice(0, 4)}/</span>
            {shortDate(dates[0])} –{' '}
            {dates[0].slice(0, 4) !== dates[dates.length - 1].slice(0, 4) && (
              <span className="bx-calendar-year">{dates[dates.length - 1].slice(0, 4)}/</span>
            )}
            {shortDate(dates[dates.length - 1])}
          </span>
          <Button
            icon={<IconRight />}
            aria-label={t('calendar.next')}
            title={t('calendar.next')}
            disabled={offset >= 21}
            onClick={() => change({ offset: offset + 7 })}
          />
          {offset > 0 && (
            <Button type="text" onClick={() => change({ offset: 0 })}>
              {t('calendar.today')}
            </Button>
          )}
        </div>
        <div className="bx-calendar-filter-toggle">
          <Button
            icon={<IconFilter />}
            aria-label={t('calendar.filters')}
            title={t('calendar.filters')}
            aria-expanded={expanded}
            onClick={() => setExpanded(!expanded)}
            type={taskId || target || expanded ? 'primary' : 'secondary'}
          />
        </div>
        <div className="bx-calendar-selectors" data-expanded={expanded}>
          <Select
            aria-label={t('records.allTasks')}
            placeholder={t('records.allTasks')}
            value={taskId}
            allowClear
            showSearch
            options={options}
            disabled={single}
            onChange={(id) => change({ taskId: id, single: undefined, target: undefined })}
          />
          <Select
            aria-label={t('calendar.anyTarget')}
            placeholder={t('calendar.anyTarget')}
            value={target || undefined}
            allowClear
            showSearch
            options={targets}
            onChange={(value) => change({ target: value })}
          />
        </div>
        {filtered && (
          <button
            type="button"
            onClick={reset}
            className="bx-link"
            aria-label={active ? t('common.reset') + ' · ' + active : t('common.reset')}
            title={active ? t('common.reset') + ' · ' + active : undefined}
          >
            {active && (
              <span className="bx-calendar-active">
                {active} <IconClose />
              </span>
            )}
            <span>{t('common.reset')}</span>
          </button>
        )}
      </div>
      <div className="bx-calendar-views">
        <FilterTabs
          label={t('calendar.view')}
          value={view}
          wrap
          options={views
            .filter((value) => value === 'all' || value === view || counts[value] > 0)
            .map((value) => ({
              value,
              label: t('calendar.' + value),
              count: counts[value],
              icon:
                value === 'all' ? undefined : (
                  <i className="bx-calendar-swatch" data-tone={value} aria-hidden="true" />
                ),
            }))}
          onChange={(value) => change({ view: value })}
        />
      </div>
    </>
  )
}

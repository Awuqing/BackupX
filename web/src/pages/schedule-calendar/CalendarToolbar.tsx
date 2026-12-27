import { Button, Select } from '@arco-design/web-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { FilterTabs } from '../../components/common/FilterTabs'
import { IconCalendarClock, IconLeft, IconRight } from '../../components/icons'
import type { ScheduleCalendar } from '../../types/schedule-calendar'
import { targetKey, utcOffset, views, type CalendarCounts } from './calendar'
import type { CalendarChange, calendarQuery } from './calendar-query'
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
  const { dates, generatedAt, timeZone, tasks } = data
  const options = useMemo(
    () => tasks.map(({ name, id }) => ({ value: id, label: name + ' · #' + id })),
    [tasks],
  )
  const targets = useMemo(() => {
    const labels = new Map<string, string>()
    for (const task of tasks) {
      if (task.verifyEnabled) labels.set('master', 'Master')
      const key = targetKey(task, 'backup')
      labels.set(
        key,
        key === 'master'
          ? 'Master'
          : task.nodePoolTag
            ? t('calendar.pool', { tag: task.nodePoolTag })
            : task.nodeName || '#' + task.nodeId,
      )
    }
    return Array.from(labels, ([value, label]) => ({ value, label }))
  }, [tasks, t])
  const zone = utcOffset(generatedAt)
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
          <span aria-live="polite">
            {dates[0]} – {dates[dates.length - 1]}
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
        <div className="bx-calendar-clock bx-muted">
          <span>
            <IconCalendarClock /> Master · {timeZone}
            {zone !== timeZone ? ' (' + zone + ')' : ''}
          </span>
          <time dateTime={generatedAt}>
            {t('calendar.asOf', { time: generatedAt.slice(0, 19).replace('T', ' ') })}
          </time>
        </div>
      </div>
      <div className="bx-calendar-selectors">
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
        {filtered && <Button onClick={reset}>{t('common.reset')}</Button>}
      </div>
      <div className="bx-calendar-views">
        <FilterTabs
          label={t('calendar.view')}
          value={view}
          wrap
          options={views.map((value) => ({
            value,
            label: t('calendar.' + value),
            count: counts[value],
          }))}
          onChange={(value) => change({ view: value })}
        />
      </div>
    </>
  )
}

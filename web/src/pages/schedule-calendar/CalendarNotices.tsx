import { Alert, Button } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import type { ScheduleCalendar } from '../../types/schedule-calendar'
import type { calendarQuery, CalendarChange } from './calendar-query'
import './calendar-notices.css'

interface Props {
  data: ScheduleCalendar
  query: ReturnType<typeof calendarQuery>
  change: CalendarChange
}

export function CalendarNotices({ data, query, change }: Props) {
  const { t } = useTranslation()
  const { issues, truncated, tasks } = data
  const { taskId, single } = query
  if (!issues.length && !single) return null
  const byId = new Map(tasks.map((task) => [task.id, task.name]))
  const visible = taskId ? issues.filter((issue) => issue.taskId === taskId) : issues
  return (
    <div className="bx-calendar-notices">
      {single && (
        <Alert
          type="info"
          content={t('calendar.single')}
          action={
            <Button size="small" onClick={() => change({ single: undefined })}>
              {t('calendar.showAll')}
            </Button>
          }
        />
      )}
      {truncated && (
        <Alert
          type="warning"
          content={t(single ? 'calendar.stillPartial' : 'calendar.truncated')}
          action={
            !single && taskId ? (
              <Button size="small" onClick={() => change({ single: 1 })}>
                {t('calendar.loadOne')}
              </Button>
            ) : undefined
          }
        />
      )}
      {!!visible.length && (
        <details>
          <summary>{t('calendar.issues', { total: visible.length })}</summary>
          {visible.slice(0, 12).map(({ taskId: id, kind, code }) => (
            <div className="bx-actions" key={id + kind + code}>
              <Link className="bx-link" to={'/backup/tasks?taskId=' + id}>
                {byId.get(id) || '#' + id}
              </Link>
              <span>
                {t('calendar.' + kind)} · {t('calendar.' + code)}
              </span>
              {!single && code === 'limit' && !taskId && (
                <button
                  type="button"
                  className="bx-link"
                  onClick={() => change({ taskId: id, single: 1, target: undefined })}
                >
                  {t('calendar.loadOne')}
                </button>
              )}
            </div>
          ))}
          {visible.length > 12 && <div className="bx-muted">{t('calendar.narrow')}</div>}
        </details>
      )}
    </div>
  )
}

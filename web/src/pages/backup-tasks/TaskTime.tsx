import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import type { BackupTaskSummary } from '../../types/backup-tasks'
import { formatDateTime } from '../../utils/format'

interface Props {
  task: BackupTaskSummary
  kind: 'backup' | 'verify' | 'last'
}

export function TaskTime({ task, kind }: Props) {
  const { t } = useTranslation()
  const value =
    kind === 'backup' ? task.nextBackupAt : kind === 'verify' ? task.nextVerifyAt : task.lastRunAt
  if (!value) return null
  const date = new Date(value)
  const full = formatDateTime(date)
  const start = date.getFullYear() === new Date().getFullYear() ? 5 : 0
  const time = <time dateTime={value}>{full.slice(start, date.getSeconds() ? 19 : 16)}</time>
  if (kind === 'last')
    return (
      <span className="bx-muted" title={full}>
        {time}
      </span>
    )
  const label = kind === 'verify' ? t('backup.verify') : t('backup.next')
  const rule = kind === 'verify' ? task.verifyCronExpr : task.cronExpr
  return (
    <Link
      className="bx-link bx-task-time"
      title={[t('menu.scheduleCalendar'), full, rule].filter(Boolean).join(' · ')}
      aria-label={[task.name, label, full, t('menu.scheduleCalendar')].join(' · ')}
      to={'/backup/calendar?taskId=' + task.id + '&view=' + kind}
    >
      {kind === 'verify' && <span>{t('calendar.verify')}</span>}
      {time}
    </Link>
  )
}

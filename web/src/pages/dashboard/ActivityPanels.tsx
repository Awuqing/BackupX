import { useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { Tag } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { RecordStatus } from '../../components/backup-records/RecordStatus'
import { formatBytes, formatDateTime } from '../../utils/format'
import type { BackupRecordSummary } from '../../types/backup-records'
import type { BackupTaskSummary } from '../../types/backup-tasks'
import { matchesProtection, matchesTaskView } from '../backup-tasks/task-filters'
import { nextTriggers, triggerPreview } from './overview'
import './activity.css'

interface TaskProps {
  tasks?: BackupTaskSummary[]
  failed: boolean
}

const nextLabels = { backup: 'backup.next', verify: 'backup.verifyNext' }

interface ProtectionProps {
  tasks?: BackupTaskSummary[]
  violated?: number
  offline?: number
  onInspect: (panel: 'sla' | 'nodes') => void
}

export function ProtectionPanel({ tasks, violated, offline, onInspect }: ProtectionProps) {
  const { t } = useTranslation()
  const count = (value?: number, urgent = false) => (
    <span className={value ? (urgent ? 'has-errors' : 'has-gaps') : ''}>{value ?? '—'}</span>
  )
  return (
    <section className="bx-panel">
      <header className="bx-panel-heading">
        <h2>{t('dashboard.coverage')}</h2>
        <Link className="bx-link" to="/backup/tasks">
          {t('menu.backupTasks')}
        </Link>
      </header>
      <div className="bx-risk-list">
        <button type="button" onClick={() => onInspect('sla')}>
          {t('dashboard.rpoLate')}
          {count(violated, true)}
        </button>
        <Link to="/backup/tasks?view=failed">
          {t('dashboard.lastFailed')}
          {count(tasks?.filter((task) => matchesTaskView(task, 'failed')).length, true)}
        </Link>
        <button type="button" onClick={() => onInspect('nodes')}>
          {t('dashboard.offline')}
          {count(offline, true)}
        </button>
        {['outsideWindow', 'noVerification', 'noRpo'].map((filter) => (
          <Link key={filter} to={'/backup/tasks?protection=' + filter}>
            {t('dashboard.' + filter)}
            {count(tasks?.filter((task) => matchesProtection(task, filter)).length)}
          </Link>
        ))}
      </div>
    </section>
  )
}

interface ActivityProps<T> {
  title: string
  link: string
  linkLabel: string
  empty: string
  failed: boolean
  items?: T[]
  preview?: T[]
  renderItem: (item: T, collapsed: boolean) => ReactNode
  detail?: ReactNode
}

function Activity<T>({
  title,
  link,
  linkLabel,
  items,
  preview = items?.slice(0, 5),
  empty,
  failed,
  renderItem,
  detail,
}: ActivityProps<T>) {
  const { t } = useTranslation()
  const [all, setAll] = useState(false)
  const expandable = !!items && !!preview && items.length > preview.length
  const expanded = expandable && all
  return (
    <section className="bx-panel">
      <header className="bx-panel-heading">
        <h2>
          {title} {detail}
        </h2>
        <Link className="bx-link" to={link}>
          {linkLabel}
        </Link>
      </header>
      {items?.length ? (
        <div className="bx-activity-list">
          {(expanded ? items : (preview ?? items)).map((item) => renderItem(item, !expanded))}
          {expandable && (
            <button
              type="button"
              className="bx-link"
              aria-expanded={expanded}
              onClick={() => setAll((value) => !value)}
            >
              {expanded ? t('dashboard.less') : t('dashboard.showAll', { count: items.length })}
            </button>
          )}
        </div>
      ) : (
        <div className="bx-activity-empty bx-muted">
          {failed ? t('dashboard.unavailable') : items ? empty : t('common.loading')}
        </div>
      )}
    </section>
  )
}

export function UpcomingPanel({ tasks, failed, now }: TaskProps & { now: number }) {
  const { t } = useTranslation()
  const triggers = tasks && nextTriggers(tasks, now)
  return (
    <Activity
      title={t('dashboard.triggers')}
      link="/backup/calendar"
      linkLabel={t('menu.scheduleCalendar')}
      items={triggers}
      preview={triggers && triggerPreview(triggers)}
      failed={failed}
      empty={t('dashboard.emptyTriggers')}
      detail={
        triggers?.length ? (
          <span className="bx-muted" title={t('dashboard.scheduleHint')}>
            {t('dashboard.localTime')}
          </span>
        ) : null
      }
      renderItem={(trigger, collapsed) => (
        <Link
          key={trigger.taskId + '-' + trigger.kind}
          className="bx-trigger"
          to={'/backup/tasks?taskId=' + trigger.taskId}
        >
          <time
            title={formatDateTime(new Date(trigger.time))}
            dateTime={new Date(trigger.time).toISOString()}
          >
            {formatDateTime(new Date(trigger.time)).slice(5, 16)}
          </time>
          <span className="bx-activity-name" title={trigger.name}>
            {trigger.name}
          </span>
          <Tag
            size="small"
            color={
              trigger.outsideWindow ? 'orange' : trigger.kind === 'verify' ? 'purple' : 'arcoblue'
            }
          >
            {t(
              trigger.outsideWindow
                ? 'dashboard.outside'
                : collapsed
                  ? nextLabels[trigger.kind]
                  : 'dashboard.' + trigger.kind,
            )}
          </Tag>
        </Link>
      )}
    />
  )
}

export function RecentPanel({ items, failed }: { items?: BackupRecordSummary[]; failed: boolean }) {
  const { t } = useTranslation()
  return (
    <Activity
      title={t('dashboard.latest')}
      link="/backup/records"
      linkLabel={t('menu.backupRecords')}
      items={items}
      failed={failed}
      empty={t('records.empty')}
      renderItem={(record) => (
        <Link
          key={record.id}
          to={'/backup/records?taskId=' + record.taskId + '&recordId=' + record.id}
        >
          <RecordStatus {...record} />
          <span className="bx-activity-name" title={record.taskName}>
            {record.taskName || t('dashboard.taskFallback', { id: record.taskId })}
          </span>
          <span className="bx-activity-target" title={record.storageTargetName}>
            {record.storageTargetName}
          </span>
          <span className="bx-activity-size">
            {record.fileSize || record.status === 'success' ? formatBytes(record.fileSize) : '—'}
          </span>
          <time dateTime={record.startedAt} title={formatDateTime(record.startedAt)}>
            {formatDateTime(record.startedAt).slice(5, 16)}
          </time>
        </Link>
      )}
    />
  )
}

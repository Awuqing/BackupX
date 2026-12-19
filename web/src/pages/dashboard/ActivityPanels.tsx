import { useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { Tag } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { RecordStatus } from '../../components/backup-records/RecordStatus'
import { formatBytes, formatDateTime } from '../../utils/format'
import type { BackupRecordSummary } from '../../types/backup-records'
import type { BackupTaskSummary } from '../../types/backup-tasks'
import { matchesProtection, matchesTaskView } from '../backup-tasks/task-filters'
import { nextTriggers } from './overview'
import './activity.css'

interface TaskProps {
  tasks?: BackupTaskSummary[]
  failed: boolean
}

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
  empty: string
  failed: boolean
  items?: T[]
  renderItem: (item: T) => ReactNode
  caption?: ReactNode
}

function Activity<T>({ title, link, items, empty, failed, renderItem, caption }: ActivityProps<T>) {
  const { t } = useTranslation()
  const [all, setAll] = useState(false)
  return (
    <section className="bx-panel">
      <header className="bx-panel-heading">
        <h2>{title}</h2>
        <Link className="bx-link" to={link}>
          {t('common.viewAll')}
        </Link>
      </header>
      {items?.length ? (
        <div className="bx-activity-list">
          {(all ? items : items.slice(0, 5)).map(renderItem)}
          {items.length > 5 && (
            <button
              type="button"
              className="bx-link"
              aria-expanded={all}
              onClick={() => setAll((value) => !value)}
            >
              {all ? t('dashboard.less') : t('dashboard.showAll', { count: items.length })}
            </button>
          )}
        </div>
      ) : (
        <div className="bx-activity-empty bx-muted">
          {failed ? t('dashboard.unavailable') : items ? empty : t('common.loading')}
        </div>
      )}
      {caption && <div className="bx-activity-caption bx-muted">{caption}</div>}
    </section>
  )
}

export function UpcomingPanel({ tasks, failed, now }: TaskProps & { now: number }) {
  const { t } = useTranslation()
  const triggers = tasks && nextTriggers(tasks, now)
  return (
    <Activity
      title={t('dashboard.triggers')}
      link="/backup/tasks?view=enabled"
      items={triggers}
      failed={failed}
      empty={t('dashboard.emptyTriggers')}
      caption={triggers?.length ? t('dashboard.scheduleHint') : null}
      renderItem={(trigger) => (
        <Link
          key={trigger.taskId + '-' + trigger.kind}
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
            {t(trigger.outsideWindow ? 'dashboard.outside' : 'dashboard.' + trigger.kind)}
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
      items={items}
      failed={failed}
      empty={t('records.empty')}
      renderItem={(record) => (
        <Link
          key={record.id}
          to={'/backup/records?taskId=' + record.taskId + '&recordId=' + record.id}
        >
          <RecordStatus status={record.status} />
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

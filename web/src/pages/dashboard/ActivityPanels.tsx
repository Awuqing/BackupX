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
  loading: boolean
  canConfirm: boolean
  onInspect: (panel: 'sla' | 'nodes') => void
}

type ProtectionCheck = {
  key: string
  count?: number
  urgent?: boolean
} & ({ to: string } | { inspect: () => void })

export function ProtectionPanel({
  tasks,
  violated,
  offline,
  loading,
  canConfirm,
  onInspect,
}: ProtectionProps) {
  const { t } = useTranslation()
  const [all, setAll] = useState(false)
  const checks: ProtectionCheck[] = [
    { key: 'rpoLate', count: violated, urgent: true, inspect: () => onInspect('sla') },
    {
      key: 'lastFailed',
      count: tasks?.filter((task) => matchesTaskView(task, 'failed')).length,
      urgent: true,
      to: '/backup/tasks?view=failed',
    },
    { key: 'offline', count: offline, urgent: true, inspect: () => onInspect('nodes') },
    ...['outsideWindow', 'noVerification', 'noRpo'].map((key) => ({
      key,
      count: tasks?.filter((task) => matchesProtection(task, key)).length,
      to: '/backup/tasks?protection=' + key,
    })),
  ]
  // 缺少计数与零次异常不同。任何未返回的检查项都必须保留。
  const issues = checks.filter((check) => check.count !== 0)
  const visible = all ? checks : issues
  const summary = loading
    ? 'common.loading'
    : !canConfirm
      ? 'dashboard.unavailable'
      : tasks?.some((task) => task.enabled)
        ? 'dashboard.checksClear'
        : 'dashboard.slaEmpty'
  return (
    <section className="bx-panel">
      <header className="bx-panel-heading">
        <h2>{t('dashboard.coverage')}</h2>
        <Link className="bx-link" to="/backup/tasks">
          {t('menu.backupTasks')}
        </Link>
      </header>
      <div className="bx-risk-list">
        {!visible.length && (
          <span className={summary === 'dashboard.checksClear' ? 'bx-checks-clear' : 'bx-muted'}>
            {t(summary)}
          </span>
        )}
        {visible.map((check) => {
          const { key, count, urgent } = check
          const content = (
            <>
              {t('dashboard.' + key)}{' '}
              <span className={count ? (urgent ? 'has-errors' : 'has-gaps') : ''}>
                {count ?? '—'}
              </span>
            </>
          )
          return 'to' in check ? (
            <Link key={key} to={check.to}>
              {content}
            </Link>
          ) : (
            <button key={key} type="button" onClick={check.inspect}>
              {content}
            </button>
          )
        })}
      </div>
      {issues.length < checks.length && (
        <div className="bx-risk-toggle">
          <button
            type="button"
            className="bx-link"
            aria-expanded={all}
            onClick={() => setAll(!all)}
          >
            {all ? t('dashboard.less') : t('dashboard.showAll', { count: checks.length })}
          </button>
        </div>
      )}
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
          <span className="bx-muted bx-trigger-zone" title={t('dashboard.scheduleHint')}>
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
          </time>{' '}
          <span className="bx-activity-name" title={trigger.name}>
            {trigger.name}
          </span>{' '}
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
          <RecordStatus {...record} />{' '}
          <span className="bx-activity-name" title={record.taskName}>
            {record.taskName || t('dashboard.taskFallback', { id: record.taskId })}
          </span>{' '}
          <span className="bx-activity-target" title={record.storageTargetName}>
            {record.storageTargetName}
          </span>{' '}
          <span className="bx-activity-size">
            {record.fileSize || record.status === 'success' ? formatBytes(record.fileSize) : '—'}
          </span>{' '}
          <time dateTime={record.startedAt} title={formatDateTime(record.startedAt)}>
            {formatDateTime(record.startedAt).slice(5, 16)}
          </time>
        </Link>
      )}
    />
  )
}

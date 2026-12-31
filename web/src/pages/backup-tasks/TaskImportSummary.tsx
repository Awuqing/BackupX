import { useTranslation } from 'react-i18next'
import { getBackupTaskTypeLabel } from '../../components/backup-tasks/field-config'
import type { TaskFile } from './task-import'

function describe(value: unknown): string {
  if (Array.isArray(value)) return value.filter((part) => typeof part === 'string').join(', ')
  return typeof value === 'string' ? value : ''
}

function describeSource(task: TaskFile['tasks'][number], kind: string) {
  if (kind === 'file') {
    const paths = Array.isArray(task.sourcePaths)
      ? task.sourcePaths.filter((path) => typeof path === 'string').map((path) => path.trim())
      : []
    return paths.filter(Boolean).join(', ') || describe(task.sourcePath).trim()
  }
  if (kind === 'sqlite') return describe(task.dbPath).trim()
  return [describe(task.dbHost).trim(), describe(task.dbName).trim()].filter(Boolean).join(' / ')
}

interface Props {
  task: TaskFile['tasks'][number]
  preview: boolean
  keepActive: boolean
}

export function TaskImportSummary({ task, preview, keepActive }: Props) {
  const { t } = useTranslation()
  const kind = describe(task.type).trim().toLowerCase()
  const type = getBackupTaskTypeLabel(kind === 'pgsql' ? 'postgresql' : kind, t)
  const pool = describe(task.nodePoolTag).trim()
  const node = pool
    ? t('transfer.pool', { name: pool })
    : describe(task.nodeName) || t('transfer.local')
  const source = describeSource(task, kind)
  const targets = describe(task.storageTargetNames)
  const replicas = describe(task.replicationTargetNames)
  const upstream = describe(task.dependsOnTaskNames)
  const active = keepActive && task.enabled === true
  const schedule = describe(task.cronExpr).trim() || t('backup.manual')
  return (
    <>
      <span className="bx-muted">{[type, node, source].filter(Boolean).join(' · ')}</span>
      {targets && (
        <span className="bx-muted">
          {t('backup.storageTarget')} · {targets}
        </span>
      )}
      {replicas && <span className="bx-muted">{t('transfer.copyTo', { names: replicas })}</span>}
      {upstream && <span className="bx-muted">{t('transfer.upstream', { names: upstream })}</span>}
      {preview && (
        <span className="bx-muted">
          {t(active ? 'transfer.willEnable' : 'transfer.willPause')} · {schedule}
          {task.verifyEnabled === true &&
            !!describe(task.verifyCronExpr) &&
            ' · ' + t('transfer.verifyAt', { cron: describe(task.verifyCronExpr) })}
        </span>
      )}
    </>
  )
}

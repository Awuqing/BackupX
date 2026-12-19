import { useTranslation } from 'react-i18next'
import { backupTaskTypeOptions } from '../../components/backup-tasks/field-config'
import type { TaskFile } from './task-import'

function describe(value: unknown): string {
  if (Array.isArray(value)) return value.filter((part) => typeof part === 'string').join(', ')
  return typeof value === 'string' ? value : ''
}

interface Props {
  task: TaskFile['tasks'][number]
  preview: boolean
  keepActive: boolean
}

export function TaskImportSummary({ task, preview, keepActive }: Props) {
  const { t } = useTranslation()
  const kind = describe(task.type).trim().toLowerCase()
  const type =
    kind === 'file'
      ? t('backup.typeFile')
      : backupTaskTypeOptions.find(({ value }) => value === kind)?.label || kind
  const pool = describe(task.nodePoolTag)
  const node = pool
    ? t('transfer.pool', { name: pool })
    : describe(task.nodeName) || t('transfer.local')
  const source =
    describe(task.sourcePaths) ||
    describe(task.sourcePath) ||
    describe(task.dbPath) ||
    [describe(task.dbHost), describe(task.dbName)].filter(Boolean).join(' / ')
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

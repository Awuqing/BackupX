import { Drawer, Tag } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import type { BackupTaskDetail, BackupTaskSummary } from '../../types/backup-tasks'
import type { StorageTargetSummary } from '../../types/storage-targets'
import { formatDateTime } from '../../utils/format'
import { canScheduleVerification } from '../../utils/verification'
import { RecordStatus } from '../backup-records/RecordStatus'
import { IconHistory } from '../icons'
import { getBackupTaskTypeLabel, getCompressionLabel, isDatabaseBackupTask } from './field-config'
import { retentionLabel } from './retention-label'
import '../common/detail-drawer.css'

interface BackupTaskDetailDrawerProps {
  visible: boolean
  task: BackupTaskDetail | null
  tasks?: BackupTaskSummary[]
  targets?: StorageTargetSummary[]
  localNodeId?: number
  onCancel: () => void
}

export function BackupTaskDetailDrawer({
  visible,
  task,
  tasks,
  targets,
  localNodeId,
  onCancel,
}: BackupTaskDetailDrawerProps) {
  const { t } = useTranslation()
  if (!task) return null
  const node = task.nodeId || localNodeId
  const backupTime = !task.enabled
    ? t('common.disabled')
    : task.nextBackupAt
      ? formatDateTime(task.nextBackupAt)
      : task.cronExpr
        ? t('backup.noSchedule')
        : task.dependsOnTaskIds?.length
          ? t('backup.onSuccess')
          : t('backup.manual')
  const targetLinks = (ids: number[], names?: string[]) =>
    ids.map((id, i) => (
      <Link key={id} className="bx-link" to={'/storage-targets?storageTargetId=' + id}>
        {names?.[i] || targets?.find((item) => item.id === id)?.name || '#' + id}
      </Link>
    ))
  const booleanLabel = (enabled: boolean) => t(enabled ? 'common.enabled' : 'common.disabled')
  return (
    <Drawer
      width="min(560px, 100vw)"
      title={t('backup.details')}
      visible={visible}
      onCancel={onCancel}
      className="bx-detail-drawer"
      unmountOnExit
      footer={
        <Link to={'/backup/records?taskId=' + task.id} className="bx-link">
          <IconHistory />
          {t('backup.viewRecords')}
        </Link>
      }
    >
      <h2>{task.name}</h2>
      <div className="bx-actions">
        <Tag size="small">
          {task.type === 'file' ? t('backup.typeFile') : getBackupTaskTypeLabel(task.type)}
        </Tag>
        <Tag size="small" color={task.enabled ? 'arcoblue' : 'gray'}>
          {booleanLabel(task.enabled)}
        </Tag>
        {task.lastStatus === 'idle' ? (
          <Tag size="small">{t('backup.idle')}</Tag>
        ) : (
          <RecordStatus status={task.lastStatus} />
        )}
      </div>
      <h3>{t('backup.upcoming')}</h3>
      <dl>
        <dt>{t('backup.lastRun')}</dt>
        <dd>{formatDateTime(task.lastRunAt)}</dd>
        <dt>{t('backup.next')}</dt>
        <dd className="bx-stack">
          {backupTime}
          {task.nextBackupOutsideWindow && (
            <Tag color="orange" size="small">
              {t('backup.outside')}
            </Tag>
          )}
          {task.cronExpr && <code>{task.cronExpr}</code>}
        </dd>
        {task.maintenanceWindows && (
          <>
            <dt>{t('backup.window')}</dt>
            <dd>
              <code>{task.maintenanceWindows}</code>
            </dd>
          </>
        )}
        {!!task.dependsOnTaskIds?.length && (
          <>
            <dt>{t('backup.depends')}</dt>
            <dd className="bx-actions">
              {task.dependsOnTaskIds.map((id) => (
                <Link
                  key={id}
                  className="bx-link"
                  to={'/backup/tasks?taskId=' + id}
                  onClick={onCancel}
                >
                  {tasks?.find((other) => other.id === id)?.name || '#' + id}
                </Link>
              ))}
            </dd>
          </>
        )}
        <dt>{t('backup.verify')}</dt>
        <dd className="bx-stack">
          {!canScheduleVerification(task) ? (
            t('records.verifyUnsupported')
          ) : task.verifyEnabled && task.verifyCronExpr?.trim() ? (
            <code>{task.verifyCronExpr}</code>
          ) : (
            booleanLabel(false)
          )}
          {task.nextVerifyAt && (
            <span>
              {t('backup.verifyNext')} · {formatDateTime(task.nextVerifyAt)}
            </span>
          )}
        </dd>
        <dt>RPO</dt>
        <dd>
          {task.slaHoursRpo ? t('backup.rpo', { hours: task.slaHoursRpo }) : t('backup.rpoNone')}
        </dd>
        <dt>{t('backup.notifyThreshold')}</dt>
        <dd>{t('backup.failures', { count: task.alertOnConsecutiveFails || 1 })}</dd>
      </dl>
      <h3>{t('backup.source')}</h3>
      <dl>
        <dt>{t('backup.node')}</dt>
        <dd>
          {task.nodePoolTag ? (
            t('backup.poolName', { pool: task.nodePoolTag })
          ) : node ? (
            <Link className="bx-link" to={'/nodes?nodeId=' + node}>
              {task.nodeName ||
                (task.nodeId && task.nodeId !== localNodeId ? '#' + node : t('backup.local'))}
            </Link>
          ) : (
            t('backup.local')
          )}
        </dd>
        {task.type === 'file' && (
          <>
            <dt>{t('backup.sourcePath')}</dt>
            <dd>{task.sourcePaths?.join('\n') || task.sourcePath || '—'}</dd>
            <dt>{t('backup.excludePatterns')}</dt>
            <dd>{task.excludePatterns?.join('\n') || '—'}</dd>
          </>
        )}
        {task.type === 'sqlite' && (
          <>
            <dt>{t('backup.sourcePath')}</dt>
            <dd>{task.dbPath || '—'}</dd>
          </>
        )}
        {isDatabaseBackupTask(task.type) && (
          <>
            <dt>{t('backup.dbHost')}</dt>
            <dd>{task.dbHost || '—'}</dd>
            <dt>{t('backup.dbPort')}</dt>
            <dd>{task.dbPort || '—'}</dd>
            <dt>{t('backup.dbUser')}</dt>
            <dd>{task.dbUser || '—'}</dd>
            <dt>{t('backup.dbName')}</dt>
            <dd>{task.dbName || '—'}</dd>
            <dt>{t('backup.dbPassword')}</dt>
            <dd>
              {t(task.maskedFields?.includes('dbPassword') ? 'backup.configured' : 'backup.unset')}
            </dd>
          </>
        )}
        {task.type === 'sqlserver' && (
          <>
            <dt>{t('backup.serverInstance')}</dt>
            <dd>{String(task.extraConfig?.instanceName || t('backup.defaultInstance'))}</dd>
            <dt>{t('backup.trustCertificate')}</dt>
            <dd>{booleanLabel(task.extraConfig?.trustServerCertificate === true)}</dd>
          </>
        )}
      </dl>
      <h3>{t('backup.policy')}</h3>
      <dl>
        <dt>{t('backup.storageTarget')}</dt>
        <dd className="bx-actions">
          {task.storageTargetIds?.length
            ? targetLinks(task.storageTargetIds, task.storageTargetNames)
            : task.storageTargetId
              ? targetLinks([task.storageTargetId], [task.storageTargetName])
              : '—'}
        </dd>
        {!!task.replicationTargetIds?.length && (
          <>
            <dt>{t('backup.replicas')}</dt>
            <dd className="bx-actions">{targetLinks(task.replicationTargetIds)}</dd>
          </>
        )}
        <dt>{t('backup.mode')}</dt>
        <dd>
          {task.extraConfig?.mysqlPitr
            ? t('records.binlog')
            : t('records.' + (task.backupMode || 'full'))}
          {task.backupMode === 'differential' &&
            ' · ' + t('backup.fullEvery', { count: task.diffFullIntervalDays || 7 })}
        </dd>
        <dt>{t('backup.retention')}</dt>
        <dd>{retentionLabel(task, t)}</dd>
        <dt>{t('backup.compression')}</dt>
        <dd>
          {task.compression === 'none'
            ? t('backup.noCompression')
            : getCompressionLabel(task.compression)}
        </dd>
        <dt>{t('backup.encrypt')}</dt>
        <dd>{booleanLabel(task.encrypt)}</dd>
        {task.tags && (
          <>
            <dt>{t('backup.tags')}</dt>
            <dd>{task.tags}</dd>
          </>
        )}
        <dt>{t('common.createdAt')}</dt>
        <dd>{formatDateTime(task.createdAt)}</dd>
        <dt>{t('common.updatedAt')}</dt>
        <dd>{formatDateTime(task.updatedAt)}</dd>
      </dl>
    </Drawer>
  )
}

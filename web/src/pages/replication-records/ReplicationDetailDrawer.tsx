import { Alert, Button, Drawer, Spin, Typography } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { RecordStatus } from '../../components/backup-records/RecordStatus'
import { useRecordDetail } from '../../components/backup-records/useRecordDetail'
import { IconRefresh, IconStorage } from '../../components/icons'
import { getReplicationRecord } from '../../services/replication-records'
import { formatBytes, formatUtcTime } from '../../utils/format'
import '../../components/common/detail-drawer.css'

interface Props {
  id: number
  onCancel: () => void
  onSettled: () => void
}

export function ReplicationDetailDrawer({ id, onCancel, onSettled }: Props) {
  const { t } = useTranslation()
  const { record, error, loading, refresh } = useRecordDetail(id, getReplicationRecord, onSettled)
  return (
    <Drawer
      className="bx-detail-drawer"
      width="min(550px, 100vw)"
      visible
      onCancel={onCancel}
      title={t('operations.copyDetail', { id })}
      footer={null}
    >
      {error && (
        <Alert
          type="error"
          content={error}
          action={<Button onClick={refresh}>{t('common.retry')}</Button>}
        />
      )}
      {loading && !record && <Spin tip={t('common.loading')} />}
      {record && (
        <>
          <div className="bx-panel-heading">
            <div className="bx-actions">
              <RecordStatus status={record.status} />
              {record.status === 'running' && (
                <span className="bx-muted">{t('operations.refreshHint')}</span>
              )}
            </div>
            <Button size="small" loading={loading} onClick={refresh} icon={<IconRefresh />}>
              {t('common.refresh')}
            </Button>
          </div>
          {record.errorMessage && (
            <Alert type="error" style={{ marginTop: 12 }} content={record.errorMessage} />
          )}
          <dl>
            <dt>{t('operations.sourceTarget')}</dt>
            <dd>
              <Link
                className="bx-link"
                to={'/storage-targets?storageTargetId=' + record.sourceTargetId}
              >
                <IconStorage />
                {record.sourceTargetName || '#' + record.sourceTargetId}
              </Link>
            </dd>
            <dt>{t('operations.destTarget')}</dt>
            <dd>
              <Link
                className="bx-link"
                to={'/storage-targets?storageTargetId=' + record.destTargetId}
              >
                <IconStorage />
                {record.destTargetName || '#' + record.destTargetId}
              </Link>
            </dd>
            <dt>{t('operations.source')}</dt>
            <dd>
              <Link className="bx-link" to={'/backup/records?recordId=' + record.backupRecordId}>
                {t('menu.backupRecords')} #{record.backupRecordId}
              </Link>
            </dd>
            <dt>{t('menu.backupTasks')}</dt>
            <dd>
              <Link className="bx-link" to={'/backup/tasks?taskId=' + record.taskId}>
                {t('operations.task', { id: record.taskId })}
              </Link>
            </dd>
          </dl>
          <h3>{t('records.result')}</h3>
          <dl>
            <dt>{t('operations.trigger')}</dt>
            <dd>
              {record.triggeredBy === 'system' ? t('operations.auto') : record.triggeredBy || '—'}
            </dd>
            <dt>{t('operations.startedUtc')}</dt>
            <dd>{formatUtcTime(record.startedAt)}</dd>
            <dt>{t('operations.completedUtc')}</dt>
            <dd>{formatUtcTime(record.completedAt)}</dd>
            <dt>{t('records.duration')}</dt>
            <dd>
              {record.completedAt ? t('records.seconds', { count: record.durationSeconds }) : '—'}
            </dd>
            <dt>{t('operations.transferSize')}</dt>
            <dd>
              {record.fileSize > 0 || record.status === 'success'
                ? formatBytes(record.fileSize)
                : '—'}
            </dd>
            <dt>{t('operations.storagePath')}</dt>
            <dd>
              <Typography.Text copyable={!!record.storagePath}>
                {record.storagePath || '—'}
              </Typography.Text>
            </dd>
            {record.checksum && (
              <>
                <dt>{t('operations.transferHash')}</dt>
                <dd>
                  <Typography.Text copyable={{ text: record.checksum }}>
                    <code>{record.checksum}</code>
                  </Typography.Text>
                  <p className="bx-muted">{t('operations.hashHint')}</p>
                </dd>
              </>
            )}
          </dl>
          <Link
            className="bx-link"
            to={'/replication/records?backupRecordId=' + record.backupRecordId}
          >
            {t('operations.viewReplicas')}
          </Link>
        </>
      )}
    </Drawer>
  )
}

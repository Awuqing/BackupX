import { Typography } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { RecordDrawer, RecordTimingFields } from '../../components/backup-records/RecordDrawer'
import { useRecordDetail } from '../../components/backup-records/useRecordDetail'
import { IconStorage } from '../../components/icons'
import { getReplicationRecord } from '../../services/replication-records'
import { formatBytes } from '../../utils/format'

interface Props {
  id: number
  onCancel: () => void
  onSettled: () => void
}

export function ReplicationDetailDrawer({ id, onCancel, onSettled }: Props) {
  const { t } = useTranslation()
  const detail = useRecordDetail(id, getReplicationRecord, onSettled)
  const { record } = detail
  return (
    <RecordDrawer
      title={t('operations.copyDetail', { id })}
      visible
      width={550}
      onCancel={onCancel}
      detail={detail}
    >
      {record && (
        <>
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
            <RecordTimingFields record={record} />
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
    </RecordDrawer>
  )
}

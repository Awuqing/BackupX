import { Tag } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import type { LogStreamHandlers } from '../../services/log-stream'
import type { BackupLogEvent } from '../../types/backup-records'
import type { RestoreRecordDetail } from '../../types/restore-records'
import type { VerificationRecordDetail } from '../../types/verification-records'
import { formatUtcTime } from '../../utils/format'
import { RecordDrawer, RecordTimingFields } from './RecordDrawer'
import { RecordLogViewer } from './RecordLogViewer'
import { useRecordDetail } from './useRecordDetail'

interface Props {
  id?: number
  title: string
  load: (id: number, signal: AbortSignal) => Promise<RestoreRecordDetail | VerificationRecordDetail>
  subscribe: (id: number, handlers: LogStreamHandlers<BackupLogEvent>) => () => void
  onCancel: () => void
  onSettled?: () => void
}

export function OperationLogDrawer({ id, title, load, subscribe, onCancel, onSettled }: Props) {
  const { t } = useTranslation()
  const detail = useRecordDetail(id, load, onSettled, 15000)
  const { record, refresh } = detail
  return (
    <RecordDrawer
      title={title}
      visible={!!id}
      onCancel={onCancel}
      detail={detail}
      badges={
        record &&
        'mode' in record && (
          <Tag size="small">
            {t(record.mode === 'deep' ? 'operations.deep' : 'operations.quick')}
          </Tag>
        )
      }
    >
      {record && (
        <>
          <h2>
            <Link className="bx-link" to={'/backup/tasks?taskId=' + record.taskId}>
              {record.taskName || t('operations.task', { id: record.taskId })}
            </Link>
          </h2>
          <dl>
            <dt>{t('operations.source')}</dt>
            <dd className="bx-stack">
              <Link className="bx-link" to={'/backup/records?recordId=' + record.backupRecordId}>
                {t('menu.backupRecords')} #{record.backupRecordId}
              </Link>
              {record.backupFileName && <span className="bx-muted">{record.backupFileName}</span>}
            </dd>
            <dt>{t('mode' in record ? 'operations.sourceNode' : 'operations.target')}</dt>
            <dd>
              {record.nodeId ? (
                <Link className="bx-link" to={'/nodes?nodeId=' + record.nodeId}>
                  {('nodeName' in record && record.nodeName) || '#' + record.nodeId}
                </Link>
              ) : (
                t('backup.local')
              )}
            </dd>
            {'hanaClearLogConfirmed' in record && record.hanaClearLogConfirmed && (
              <>
                <dt>SAP HANA</dt>
                <dd>{t('restoreDialog.hanaAccepted')}</dd>
              </>
            )}
            {'sourceTargetId' in record && !!record.sourceTargetId && (
              <>
                <dt>{t('restoreSource.selected')}</dt>
                <dd>
                  <Link
                    className="bx-link"
                    to={'/storage-targets?storageTargetId=' + record.sourceTargetId}
                  >
                    {record.sourceTargetName} #{record.sourceTargetId}
                  </Link>
                </dd>
              </>
            )}
            {'selectedPathCount' in record && !!record.selectedPathCount && (
              <>
                <dt>{t('restoreDialog.scope')}</dt>
                <dd className="bx-stack">
                  <span>{t('restoreDialog.pathCount', { count: record.selectedPathCount })}</span>
                  <Link
                    className="bx-link"
                    to={`/restore/files?taskId=${record.taskId}&recordId=${record.backupRecordId}`}
                  >
                    {t('menu.fileRecovery')}
                  </Link>
                </dd>
              </>
            )}
            {'newDirectoryOnly' in record && record.newDirectoryOnly && (
              <>
                <dt>{t('restoreDialog.writeMode')}</dt>
                <dd>{t('restoreDialog.newDirectory')}</dd>
              </>
            )}
            {'targetPath' in record && record.targetPath && (
              <>
                <dt>{t('operations.restoreDirectory')}</dt>
                <dd>{record.targetPath}</dd>
              </>
            )}
            {'restoreTime' in record && record.restoreTime && (
              <>
                <dt>{t('operations.restorePoint')}</dt>
                <dd>{formatUtcTime(record.restoreTime)}</dd>
              </>
            )}
            {'summary' in record && record.summary && (
              <>
                <dt>{t('operations.verifySummary')}</dt>
                <dd>{record.summary}</dd>
              </>
            )}
            <dt>{t('operations.trigger')}</dt>
            <dd>{record.triggeredBy || '—'}</dd>
            <RecordTimingFields record={record} />
          </dl>
          <RecordLogViewer
            key={record.id}
            record={record}
            refresh={refresh}
            subscribe={subscribe}
          />
        </>
      )}
    </RecordDrawer>
  )
}

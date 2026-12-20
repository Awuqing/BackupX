import { Alert, Button, Message, Popconfirm, Table, Tag, Typography } from '@arco-design/web-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router-dom'
import { BackupRecordLogDrawer } from '../../components/backup-records/BackupRecordLogDrawer'
import { RecordTimes } from '../../components/backup-records/RecordTimes'
import { RecordStatus } from '../../components/backup-records/RecordStatus'
import { RecordEmpty, RecordStatusTabs, RecordPagination } from './RecordControls'
import { PageHeading } from '../../components/common/PageHeading'
import { IconRefresh, IconSafe } from '../../components/icons'
import { backupEvents } from '../../hooks/useEventRefresh'
import { getBackupRecordPage, setBackupRecordLock } from '../../services/backup-records'
import { useAuthStore } from '../../stores/auth'
import type { BackupRecordSummary } from '../../types/backup-records'
import { resolveErrorMessage } from '../../utils/error'
import { formatBytes } from '../../utils/format'
import { canWrite } from '../../utils/permissions'
import { changeRecordFilter, positiveId, recordPageQuery } from './record-filters'
import { useRecordPage } from './useRecordPage'
import { RecordFilters } from './RecordFilters'
import { ArchiveConflictsDialog } from './ArchiveConflictsDialog'

export function BackupRecordsPage() {
  const { t } = useTranslation()
  const writable = useAuthStore((state) => canWrite(state.user))
  const [params, setParams] = useSearchParams()
  const [lockBusyId, setLockBusyId] = useState<number | null>(null)
  const selectedId = positiveId(params.get('recordId'))
  const listParams = new URLSearchParams(params)
  listParams.delete('recordId')
  listParams.delete('conflicts')
  const conflictPage = positiveId(params.get('conflicts'))
  const key = listParams.toString()
  const query = useMemo(() => recordPageQuery(new URLSearchParams(key)), [key])
  const { result, loading, error, refresh } = useRecordPage(
    query,
    getBackupRecordPage,
    backupEvents,
    t('records.loadFailed'),
  )

  function change(values: Record<string, string | number | undefined>) {
    setParams(changeRecordFilter(params, values), { replace: true })
  }

  async function toggleLock(record: BackupRecordSummary) {
    setLockBusyId(record.id)
    try {
      await setBackupRecordLock(record.id, !record.locked)
      Message.success(t(record.locked ? 'records.unlockDone' : 'records.lockDone'))
      refresh()
    } catch (reason) {
      Message.error(resolveErrorMessage(reason))
    } finally {
      setLockBusyId(null)
    }
  }

  const columns = [
    {
      title: t('records.taskStatus'),
      dataIndex: 'taskName',
      className: 'bx-row-main',
      render: (_: unknown, record: BackupRecordSummary) => (
        <div className="bx-stack">
          <Link className="bx-link" to={`/backup/tasks?taskId=${record.taskId}`}>
            {record.taskName || '#' + record.taskId}
          </Link>
          <div className="bx-actions">
            <RecordStatus {...record} />
            {record.locked && (
              <Tag color="orange" size="small">
                {t('records.locked')}
              </Tag>
            )}
            <span className="bx-muted">#{record.id}</span>
          </div>
        </div>
      ),
    },
    {
      title: t('records.artifact'),
      dataIndex: 'fileName',
      className: 'bx-artifact',
      render: (_: unknown, record: BackupRecordSummary) => (
        <div className="bx-stack">
          <span className="bx-mobile-label">{t('records.artifact')}</span>
          {record.fileName ? (
            <span>{record.fileName}</span>
          ) : (
            <span className="bx-muted">
              {t(record.status === 'running' ? 'records.awaitingArtifact' : 'records.noArtifact')}
            </span>
          )}
          {record.status === 'success' ? (
            <span className="bx-muted">
              {t('records.' + (record.backupKind || 'full'))} · {formatBytes(record.fileSize)}
            </span>
          ) : record.fileSize > 0 ? (
            <span className="bx-muted">{formatBytes(record.fileSize)}</span>
          ) : null}
          {record.checksum && (
            <Typography.Text
              className="bx-muted"
              copyable={{ text: record.checksum }}
              title={record.checksum}
            >
              SHA-256 {record.checksum.slice(0, 12)}…
            </Typography.Text>
          )}
        </div>
      ),
    },
    {
      title: t('records.time'),
      dataIndex: 'startedAt',
      render: (_: unknown, record: BackupRecordSummary) => <RecordTimes record={record} />,
    },
    {
      title: t('records.result'),
      dataIndex: 'storageTargetName',
      render: (_: unknown, record: BackupRecordSummary) => (
        <div className="bx-stack">
          <span className="bx-mobile-label">{t('records.result')}</span>
          {record.storageTargetName || '—'}
          {record.errorMessage && (
            <span className="bx-record-error" title={record.errorMessage}>
              {record.errorMessage}
            </span>
          )}
        </div>
      ),
    },
    {
      title: t('common.actions'),
      dataIndex: 'actions',
      className: 'bx-row-actions',
      width: writable ? 155 : 94,
      render: (_: unknown, record: BackupRecordSummary) => (
        <div className="bx-actions">
          <Button size="small" type="text" onClick={() => change({ recordId: record.id })}>
            {t('records.detail')}
          </Button>
          {writable &&
            record.status === 'success' &&
            (record.locked ? (
              <Popconfirm title={t('records.unlockConfirm')} onOk={() => toggleLock(record)}>
                <Button
                  size="small"
                  type="text"
                  status="warning"
                  disabled={lockBusyId !== null}
                  loading={lockBusyId === record.id}
                >
                  {t('records.unlock')}
                </Button>
              </Popconfirm>
            ) : (
              <Button
                size="small"
                type="text"
                disabled={lockBusyId !== null}
                loading={lockBusyId === record.id}
                onClick={() => void toggleLock(record)}
              >
                {t('records.lock')}
              </Button>
            ))}
        </div>
      ),
    },
  ]

  return (
    <div className="bx-page">
      <PageHeading title={t('records.title')} description={t('records.intro')}>
        <Button icon={<IconSafe />} onClick={() => change({ conflicts: 1 })}>
          {t('archiveConflicts.open')}
        </Button>
        <Button icon={<IconRefresh />} loading={loading} onClick={refresh}>
          {t('common.refresh')}
        </Button>
      </PageHeading>
      <section className="bx-panel">
        <RecordStatusTabs
          status={query.status}
          partial={!!query.partial}
          counts={result?.counts}
          change={change}
        />
        <RecordFilters
          query={query}
          onChange={change}
          onReset={() => setParams({}, { replace: true })}
        />
        {error ? (
          <Alert
            type="error"
            content={error}
            action={<Button onClick={refresh}>{t('common.retry')}</Button>}
          />
        ) : (
          <Table
            className="bx-data-table"
            border={false}
            rowKey="id"
            loading={loading && !result}
            columns={columns}
            data={result?.items ?? []}
            pagination={false}
            noDataElement={<RecordEmpty query={query} loading={loading} />}
          />
        )}
        <RecordPagination result={result} change={change} />
      </section>
      {conflictPage && !selectedId && (
        <ArchiveConflictsDialog
          taskId={query.taskId}
          page={conflictPage}
          onPage={(conflicts) => change({ conflicts })}
        />
      )}
      <BackupRecordLogDrawer
        key={selectedId}
        visible={!!selectedId}
        recordId={selectedId}
        onCancel={() => change({ recordId: undefined })}
        onChanged={refresh}
      />
    </div>
  )
}

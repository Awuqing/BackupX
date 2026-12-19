import { Alert, Button, Empty, Table } from '@arco-design/web-react'
import { useMemo, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router-dom'
import { RecordStatus } from '../../components/backup-records/RecordStatus'
import { RecordTimes } from '../../components/backup-records/RecordTimes'
import { PageHeading } from '../../components/common/PageHeading'
import { IconRefresh } from '../../components/icons'
import { replicationEvents, verificationEvents } from '../../hooks/useEventRefresh'
import {
  getOperationPage,
  type OperationKind,
  type OperationRecord,
} from '../../services/operation-records'
import { formatBytes, formatUtcTime } from '../../utils/format'
import { changeRecordFilter, operationPageQuery, positiveId } from './record-filters'
import { RecordPagination, RecordStatusTabs } from './RecordControls'
import { RecordFilters } from './RecordFilters'
import { useRecordPage } from './useRecordPage'

const operations = {
  restore: {
    title: 'menu.restoreRecords',
    intro: 'operations.restoreHint',
    column: 'operations.target',
    events: new Set(['restore_success', 'restore_failed']),
  },
  verify: {
    title: 'menu.verification',
    intro: 'operations.verifyHint',
    column: 'operations.mode',
    events: verificationEvents,
  },
  replication: {
    title: 'menu.replication',
    intro: 'operations.replicationHint',
    column: 'operations.route',
    events: replicationEvents,
  },
}

function OperationResult({ item }: { item: OperationRecord }) {
  const { t } = useTranslation()
  if ('mode' in item)
    return (
      <>
        <span>{t(item.mode === 'deep' ? 'operations.deep' : 'operations.quick')}</span>
        {item.summary && <span className="bx-muted">{item.summary}</span>}
      </>
    )
  if ('destTargetId' in item)
    return (
      <>
        <Link className="bx-link" to={'/storage-targets?storageTargetId=' + item.sourceTargetId}>
          {item.sourceTargetName || '#' + item.sourceTargetId}
        </Link>
        <span>
          →{' '}
          <Link className="bx-link" to={'/storage-targets?storageTargetId=' + item.destTargetId}>
            {item.destTargetName || '#' + item.destTargetId}
          </Link>
        </span>
        <span className="bx-muted">{formatBytes(item.fileSize)}</span>
      </>
    )
  return (
    <>
      {item.nodeId ? (
        <Link className="bx-link" to={'/nodes?nodeId=' + item.nodeId}>
          {item.nodeName || '#' + item.nodeId}
        </Link>
      ) : (
        t('backup.local')
      )}
      {item.restoreTime && (
        <span className="bx-muted">
          {t('operations.restorePoint')} {formatUtcTime(item.restoreTime)}
        </span>
      )}
    </>
  )
}

interface Props {
  kind: OperationKind
  children: (id: number | undefined, close: () => void, refresh: () => void) => ReactNode
}

export function OperationRecords({ kind, children }: Props) {
  const { t } = useTranslation()
  const [params, setParams] = useSearchParams()
  const config = operations[kind]
  const detailKey = kind + 'Id'
  const selected = positiveId(params.get(detailKey))
  const filters = new URLSearchParams(params)
  filters.delete(detailKey)
  const key = filters.toString()
  const query = useMemo(() => operationPageQuery(kind, new URLSearchParams(key)), [kind, key])
  const { result, error, loading, refresh } = useRecordPage(
    query,
    getOperationPage,
    config.events,
    t('operations.loadFailed'),
  )

  function change(values: Record<string, string | number | undefined>) {
    setParams(changeRecordFilter(params, values), { replace: true })
  }

  const columns = [
    {
      title: t('records.taskStatus'),
      dataIndex: 'taskId',
      className: 'bx-row-main',
      render: (_: unknown, item: OperationRecord) => (
        <div className="bx-stack">
          <Link className="bx-link" to={'/backup/tasks?taskId=' + item.taskId}>
            {('taskName' in item && item.taskName) || t('operations.task', { id: item.taskId })}
          </Link>
          <div className="bx-actions">
            <RecordStatus status={item.status} />
            <span className="bx-muted">#{item.id}</span>
          </div>
          {item.triggeredBy && (
            <span className="bx-muted">
              {t('operations.trigger')} · {item.triggeredBy}
            </span>
          )}
        </div>
      ),
    },
    {
      title: t('operations.source'),
      dataIndex: 'backupRecordId',
      className: 'bx-artifact',
      render: (_: unknown, item: OperationRecord) => (
        <div className="bx-stack">
          <span className="bx-mobile-label">{t('operations.source')}</span>
          <Link className="bx-link" to={'/backup/records?recordId=' + item.backupRecordId}>
            {t('menu.backupRecords')} #{item.backupRecordId}
          </Link>
          {'backupFileName' in item && item.backupFileName && (
            <span className="bx-muted">{item.backupFileName}</span>
          )}
        </div>
      ),
    },
    {
      title: t(config.column),
      dataIndex: 'errorMessage',
      render: (_: unknown, item: OperationRecord) => (
        <div className="bx-stack">
          <span className="bx-mobile-label">{t(config.column)}</span>
          <OperationResult item={item} />
          {item.errorMessage && (
            <span className="bx-record-error" title={item.errorMessage}>
              {item.errorMessage}
            </span>
          )}
        </div>
      ),
    },
    {
      title: t('records.time'),
      dataIndex: 'startedAt',
      render: (_: unknown, item: OperationRecord) => <RecordTimes record={item} />,
    },
    {
      title: t('common.actions'),
      dataIndex: 'actions',
      className: 'bx-row-actions',
      width: 128,
      render: (_: unknown, item: OperationRecord) => (
        <Button size="small" onClick={() => change({ [detailKey]: item.id })}>
          {t(kind === 'replication' ? 'records.detail' : 'operations.logs')}
        </Button>
      ),
    },
  ]

  return (
    <div className="bx-page">
      <PageHeading title={t(config.title)} description={t(config.intro)}>
        <Button icon={<IconRefresh />} loading={loading} onClick={refresh}>
          {t('common.refresh')}
        </Button>
      </PageHeading>
      <section className="bx-panel">
        <RecordStatusTabs status={query.status} counts={result?.counts} change={change} />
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
            pagination={false}
            loading={loading && !result}
            data={result?.items ?? []}
            columns={columns}
            noDataElement={
              <Empty
                description={
                  loading ? (
                    t('common.loading')
                  ) : key ? (
                    t('records.none')
                  ) : (
                    <div className="bx-stack">
                      {t('common.noData')}
                      <Link to="/backup/records?status=success">
                        {t('operations.successfulBackups')}
                      </Link>
                    </div>
                  )
                }
              />
            }
          />
        )}
        <RecordPagination result={result} change={change} />
      </section>
      {children(selected, () => change({ [detailKey]: undefined }), refresh)}
    </div>
  )
}

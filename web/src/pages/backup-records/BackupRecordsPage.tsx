import {
  Alert,
  Button,
  Empty,
  Message,
  Pagination,
  Popconfirm,
  Select,
  Table,
  Tag,
  Typography,
} from '@arco-design/web-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router-dom'
import { BackupRecordLogDrawer } from '../../components/backup-records/BackupRecordLogDrawer'
import { RecordStatus } from '../../components/backup-records/RecordStatus'
import { FilterTabs } from '../../components/common/FilterTabs'
import { PageHeading } from '../../components/common/PageHeading'
import { IconRefresh } from '../../components/icons'
import { backupEvents, useEventRefresh } from '../../hooks/useEventRefresh'
import { getBackupRecordPage, setBackupRecordLock } from '../../services/backup-records'
import { useAuthStore } from '../../stores/auth'
import type { BackupRecordPage, BackupRecordSummary } from '../../types/backup-records'
import { resolveErrorMessage } from '../../utils/error'
import { formatBytes } from '../../utils/format'
import { canWrite } from '../../utils/permissions'
import { changeRecordFilter, positiveId, recordPageQuery, recordPageSizes } from './record-filters'
import { RecordFilters } from './RecordFilters'

function utcTime(value?: string) {
  if (!value || !Number.isFinite(Date.parse(value))) return '—'
  return new Date(value).toISOString().slice(0, 19).replace('T', ' ')
}

export function BackupRecordsPage() {
  const { t } = useTranslation()
  const writable = useAuthStore((state) => canWrite(state.user))
  const [params, setParams] = useSearchParams()
  const [response, setResponse] = useState<{ key: string; page: BackupRecordPage }>()
  const [reload, setReload] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [lockBusyId, setLockBusyId] = useState<number | null>(null)
  const selectedId = positiveId(params.get('recordId'))
  const listParams = new URLSearchParams(params)
  listParams.delete('recordId')
  const key = listParams.toString()
  const query = useMemo(() => recordPageQuery(new URLSearchParams(key)), [key])
  const result = response?.key === key ? response.page : undefined
  useEventRefresh(backupEvents, refresh, result?.counts.running ? 15_000 : undefined)

  useEffect(() => {
    const controller = new AbortController()
    setLoading(true)
    setError('')
    void getBackupRecordPage(query, controller.signal)
      .then((page) => {
        if (!controller.signal.aborted) setResponse({ key, page })
      })
      .catch((reason) => {
        if (controller.signal.aborted) return
        setResponse(undefined)
        setError(resolveErrorMessage(reason, t('records.loadFailed')))
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [key, query, reload, t])

  function refresh() {
    setReload((version) => version + 1)
  }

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

  const counts = result?.counts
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
            <RecordStatus status={record.status} />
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
          <span>{record.fileName || '—'}</span>
          <span className="bx-muted">
            {t('records.' + (record.backupKind || 'full'))} · {formatBytes(record.fileSize)}
          </span>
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
      render: (_: unknown, record: BackupRecordSummary) => (
        <div className="bx-stack">
          <span className="bx-mobile-label">{t('records.time')}</span>
          <time dateTime={record.startedAt}>{utcTime(record.startedAt)}</time>
          <time className="bx-muted" dateTime={record.completedAt}>
            {utcTime(record.completedAt)}
          </time>
          <span className="bx-muted">
            {t('records.seconds', { count: record.durationSeconds })}
          </span>
        </div>
      ),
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
        <Button icon={<IconRefresh />} loading={loading} onClick={refresh}>
          {t('common.refresh')}
        </Button>
      </PageHeading>
      <section className="bx-panel">
        <FilterTabs
          label={t('records.status')}
          value={query.status ?? ''}
          onChange={(status) => change({ status })}
          options={[
            {
              value: '',
              label: t('records.all'),
              count: counts && Object.values(counts).reduce((sum, n) => sum + n, 0),
            },
            {
              value: 'running',
              label: t('records.statusRunning'),
              count: counts && (counts.running ?? 0),
            },
            {
              value: 'success',
              label: t('records.statusSuccess'),
              count: counts && (counts.success ?? 0),
            },
            {
              value: 'failed',
              label: t('records.statusFailed'),
              count: counts && (counts.failed ?? 0),
            },
          ]}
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
            noDataElement={
              <Empty
                description={
                  loading ? t('common.loading') : key ? t('records.none') : t('records.empty')
                }
              />
            }
          />
        )}
        {result && result.total > 0 && (
          <div className="bx-record-pages">
            <span className="bx-muted" aria-live="polite">
              {t('records.total', { count: result.total })}
            </span>
            <Select
              aria-label={t('records.perPage', { count: result.pageSize })}
              style={{ width: 132 }}
              value={result.pageSize}
              options={recordPageSizes.map((value) => ({
                value,
                label: t('records.perPage', { count: value }),
              }))}
              onChange={(pageSize) => change({ pageSize })}
            />
            <Pagination
              current={result.page}
              total={result.total}
              pageSize={result.pageSize}
              size="small"
              onChange={(page) => change({ page })}
            />
          </div>
        )}
      </section>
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

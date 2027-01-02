import { Button, Empty, Pagination, Select } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import type { OperationQuery } from '../../services/operation-records'
import type {
  BackupRecordListFilter,
  BackupRecordPageQuery,
  RecordPage,
} from '../../types/backup-records'
import { FilterTabs } from '../../components/common/FilterTabs'
import { recordPageSizes } from './record-filters'
import './record-filters.css'

type Change = (values: Record<string, string | number | undefined>) => void

export function RecordEmpty({
  loading,
  query,
}: {
  loading: boolean
  query: BackupRecordPageQuery | OperationQuery
}) {
  const { t } = useTranslation()
  if (loading) return <Empty description={t('common.loading')} />
  // 本机节点为 0，未锁定为 false，两者都是有效的筛选条件。
  const filtered = Object.entries(query).some(
    ([key, value]) => !['page', 'pageSize', 'kind'].includes(key) && value !== undefined,
  )
  const operation = 'kind' in query
  return (
    <Empty
      description={
        <div className="bx-record-empty">
          {t(filtered ? 'records.none' : operation ? 'common.noData' : 'records.empty')}
          {filtered ? (
            <Link to="." replace>
              {t('common.viewAll')}
            </Link>
          ) : operation ? (
            <Link to="/backup/records?status=success">{t('operations.successfulBackups')}</Link>
          ) : (
            <Link to="/backup/tasks">{t('menu.backupTasks')}</Link>
          )}
        </div>
      }
    />
  )
}

export function RecordStatusTabs({
  status,
  partial,
  counts: pageCounts,
  change,
}: {
  status: BackupRecordListFilter['status']
  partial?: boolean
  counts?: RecordPage<unknown>['counts']
  change: Change
}) {
  const { t } = useTranslation()
  // 部分写入是成功记录的子集，避免将其计数重复加到全部记录。
  const counts = partial ? undefined : pageCounts
  return (
    <FilterTabs
      label={t('records.status')}
      wrap={partial !== undefined}
      value={partial ? 'partial' : (status ?? '')}
      onChange={(status) =>
        change(
          status === 'partial'
            ? { partial: 'true', status: undefined }
            : { status, partial: undefined },
        )
      }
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
        ...(partial === undefined
          ? []
          : [
              {
                value: 'deleting',
                label: t('records.statusDeleting'),
                count: counts && (counts.deleting ?? 0),
              },
              {
                value: 'partial',
                label: t('records.partialFilter'),
                count: partial ? pageCounts?.success : undefined,
              },
            ]),
      ]}
    />
  )
}

export function RecordPagination({
  result,
  change,
}: {
  result?: Pick<RecordPage<unknown>, 'total' | 'page' | 'pageSize'>
  change: Change
}) {
  const { t } = useTranslation()
  if (!result?.total) return null
  return (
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
  )
}

export function RecordDates({
  query,
  onChange,
}: {
  query: BackupRecordListFilter
  onChange: Change
}) {
  const { t } = useTranslation()
  const from = query.dateFrom?.slice(0, 10) || ''
  const to = query.dateTo?.slice(0, 10) || ''

  function recentDays(days: number) {
    const now = new Date()
    const end = now.toISOString().slice(0, 10)
    now.setUTCDate(now.getUTCDate() - days + 1)
    onChange({ from: now.toISOString().slice(0, 10), to: end })
  }

  return (
    <>
      <input
        type="date"
        title={t('records.from')}
        aria-label={t('records.from')}
        value={from}
        max={to || undefined}
        onChange={(event) => onChange({ from: event.target.value })}
      />
      <input
        type="date"
        title={t('records.to')}
        aria-label={t('records.to')}
        value={to}
        min={from || undefined}
        onChange={(event) => onChange({ to: event.target.value })}
      />
      <Button onClick={() => recentDays(1)}>{t('records.today')}</Button>
      <Button onClick={() => recentDays(7)}>{t('records.week')}</Button>
    </>
  )
}

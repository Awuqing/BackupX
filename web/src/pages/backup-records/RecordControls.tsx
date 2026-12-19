import { Button, Pagination, Select } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import type { BackupRecordListFilter, RecordPage } from '../../types/backup-records'
import { FilterTabs } from '../../components/common/FilterTabs'
import { recordPageSizes } from './record-filters'
import './record-filters.css'

type Change = (values: Record<string, string | number | undefined>) => void

export function RecordStatusTabs({
  status,
  counts,
  change,
}: {
  status: BackupRecordListFilter['status']
  counts?: RecordPage<unknown>['counts']
  change: Change
}) {
  const { t } = useTranslation()
  return (
    <FilterTabs
      label={t('records.status')}
      value={status ?? ''}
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
      {' '}
      <input
        type="date"
        aria-label={t('records.from')}
        value={from}
        max={to || undefined}
        onChange={(event) => onChange({ from: event.target.value })}
      />
      <input
        type="date"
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

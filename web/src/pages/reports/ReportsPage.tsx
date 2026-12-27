import { Alert, Button, Input, Message, Select } from '@arco-design/web-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router-dom'
import { FilterTabs } from '../../components/common/FilterTabs'
import { PageHeading } from '../../components/common/PageHeading'
import { IconDownload, IconRefresh, IconSearch } from '../../components/icons'
import { backupEvents, verificationEvents } from '../../hooks/useEventRefresh'
import { useLiveQuery } from '../../hooks/useLiveQuery'
import { downloadComplianceCSV, fetchComplianceReport } from '../../services/reports'
import { resolveErrorMessage } from '../../utils/error'
import { formatUtcTime } from '../../utils/format'
import { RecordPagination } from '../backup-records/RecordControls'
import { changeRecordFilter, positiveId, recordPageSizes } from '../backup-records/record-filters'
import { ReportMetrics } from './ReportMetrics'
import { ReportTable } from './ReportTable'
import { checks, filterRows, ranges, reportQuery, risks } from './report-filters'
import './reports.css'

const events = new Set([...backupEvents, ...verificationEvents])

export function ReportsPage() {
  const { t } = useTranslation()
  const [params, setParams] = useSearchParams()
  const { days, risk, verification, q } = reportQuery(params)
  const [exporting, setExporting] = useState(false)
  const {
    result: report,
    loading,
    error,
    refresh,
  } = useLiveQuery(days, fetchComplianceReport, events, t('reports.loadFailed'), (data) =>
    data.tasks.some((row) => row.verificationStatus === 'running' || row.lastStatus === 'running'),
  )
  const filtered = !!(risk || verification || q)
  const matches = filterRows(report?.tasks ?? [], { verification, q })
  const rows = risk ? matches.filter((row) => row.risk === risk) : matches
  const pageSize = recordPageSizes.find((size) => size === Number(params.get('pageSize'))) ?? 20
  const page = Math.min(
    positiveId(params.get('page')) ?? 1,
    Math.max(1, Math.ceil(rows.length / pageSize)),
  )

  function change(values: Record<string, string | number | undefined>) {
    setParams(changeRecordFilter(params, values), { replace: true })
  }

  async function download() {
    setExporting(true)
    try {
      await downloadComplianceCSV(days, { risk, verification, q: q.trim() || undefined })
      Message.success(t('reports.exported'))
    } catch (reason) {
      Message.error(resolveErrorMessage(reason, t('reports.exportFailed')))
    } finally {
      setExporting(false)
    }
  }

  return (
    <div className="bx-page bx-reports">
      <PageHeading title={t('menu.reports')} description={t('reports.intro')}>
        <Select
          aria-label={t('reports.range')}
          style={{ width: 138 }}
          value={days}
          onChange={(days) => change({ days })}
          options={ranges.map((value) => ({ value, label: t('reports.days', { count: value }) }))}
        />
        <Button icon={<IconRefresh />} onClick={refresh} loading={loading}>
          {t('common.refresh')}
        </Button>
        <Button
          type="primary"
          icon={<IconDownload />}
          onClick={download}
          loading={exporting}
          disabled={loading || !rows.length}
        >
          {t(filtered ? 'reports.filtered' : 'reports.export')}
        </Button>
      </PageHeading>
      <ReportMetrics report={report} />
      <section className="bx-panel">
        <FilterTabs
          wrap
          compactCounts
          label={t('reports.risk')}
          value={risk ?? ''}
          onChange={(risk) => change({ risk })}
          options={[
            { value: '', label: t('records.allTasks'), count: report && matches.length },
            ...risks.map((value) => ({
              value,
              label: t('reports.' + value),
              collapseIfAll: value === 'ok',
              count: report && matches.filter((row) => row.risk === value).length,
            })),
          ]}
        />
        <div className="bx-tools">
          <div className="bx-search-field">
            <Input
              prefix={<IconSearch />}
              aria-label={t('reports.search')}
              placeholder={t('reports.search')}
              allowClear
              maxLength={128}
              value={q}
              onChange={(q) => change({ q })}
            />
          </div>
          <Select
            aria-label={t('reports.allChecks')}
            placeholder={t('reports.allChecks')}
            style={{ width: 196 }}
            value={verification}
            options={checks.map((value) => ({ value, label: t('reports.' + value) }))}
            allowClear
            onChange={(verification) => change({ verification })}
          />
          {filtered && (
            <Button
              onClick={() => change({ risk: undefined, verification: undefined, q: undefined })}
            >
              {t('common.reset')}
            </Button>
          )}
          {report && (
            <time className="bx-muted" dateTime={report.generatedAt}>
              {t('reports.updated', { time: formatUtcTime(report.generatedAt) })}
            </time>
          )}
        </div>
        {error ? (
          <Alert
            type="error"
            content={error}
            action={<Button onClick={refresh}>{t('common.retry')}</Button>}
          />
        ) : (
          <ReportTable
            rows={rows.slice((page - 1) * pageSize, page * pageSize)}
            loading={loading && !report}
            filtered={filtered}
          />
        )}
        <RecordPagination result={{ total: rows.length, pageSize, page }} change={change} />
      </section>
    </div>
  )
}

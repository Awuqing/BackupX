import { Alert, Button, Message } from '@arco-design/web-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router-dom'
import { PageHeading } from '../../components/common/PageHeading'
import { IconRefresh } from '../../components/icons'
import { useLiveQuery } from '../../hooks/useLiveQuery'
import { exportAuditLogs, listAuditLogs } from '../../services/audit'
import { resolveErrorMessage } from '../../utils/error'
import { RecordPagination } from '../backup-records/RecordControls'
import { changeRecordFilter } from '../backup-records/record-filters'
import { AuditDelivery } from './AuditDelivery'
import { AuditFiltersForm } from './AuditFiltersForm'
import { AuditRetention } from './AuditRetention'
import { AuditTable } from './AuditTable'
import { auditFilters, auditQuery, type AuditFilters } from './audit-filters'

const events = new Set<string>()
async function load(query: ReturnType<typeof auditQuery>, signal: AbortSignal) {
  return query ? listAuditLogs(query.list, signal) : undefined
}

export function AuditLogsPage() {
  const { t } = useTranslation()
  const [params, setParams] = useSearchParams()
  const [exporting, setExporting] = useState(false)
  const filters = auditFilters(params)
  const query = useMemo(() => auditQuery(params), [params])
  const { result, loading, error, refresh } = useLiveQuery(
    query,
    load,
    events,
    t('audit.loadFailed'),
  )
  const total = result?.total ?? 0
  useEffect(() => {
    if (!query || !result) return
    const last = Math.max(1, Math.ceil(result.total / query.pageSize))
    if (query.page > last) setParams(changeRecordFilter(params, { page: last }), { replace: true })
  }, [query, result, params, setParams])

  function change(values: Record<string, string | number | undefined>) {
    setParams(changeRecordFilter(params, values), { replace: true })
  }
  function apply(values: AuditFilters) {
    const next = new URLSearchParams()
    if (query && query.pageSize !== 20) next.set('pageSize', String(query.pageSize))
    for (const [key, value] of Object.entries(values)) {
      if (value?.trim()) next.set(key, value.trim())
    }
    if (next.toString() === params.toString()) refresh()
    else setParams(next, { replace: true })
  }
  async function download() {
    if (!query || !total || exporting) return
    setExporting(true)
    try {
      await exportAuditLogs(query.filters)
      Message.success(t('audit.exported'))
    } catch (reason) {
      Message.error(resolveErrorMessage(reason, t('audit.exportFailed')))
    } finally {
      setExporting(false)
    }
  }

  return (
    <div className="bx-page">
      <PageHeading title={t('menu.audit')} description={t('audit.intro')}>
        <Button
          aria-label={t('common.refresh')}
          title={t('common.refresh')}
          icon={<IconRefresh />}
          onClick={refresh}
          loading={loading}
          disabled={!query}
        >
          <span className="bx-audit-wide">{t('common.refresh')}</span>
        </Button>
        <AuditDelivery />
        <AuditRetention />
      </PageHeading>
      <section className="bx-panel">
        <AuditFiltersForm
          key={JSON.stringify(filters)}
          filters={filters}
          total={total}
          apply={apply}
          exporting={exporting}
          download={download}
        />
        {!query ? (
          <Alert type="warning" content={t('audit.invalidRange')} />
        ) : error ? (
          <Alert
            type="error"
            content={error}
            action={<Button onClick={refresh}>{t('common.retry')}</Button>}
          />
        ) : (
          <>
            <AuditTable items={result?.items ?? []} loading={loading && !result} narrow={change} />
            <RecordPagination
              result={{ total, page: query.page, pageSize: query.pageSize }}
              change={change}
            />
          </>
        )}
      </section>
    </div>
  )
}

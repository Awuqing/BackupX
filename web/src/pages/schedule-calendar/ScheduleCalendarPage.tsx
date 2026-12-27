import { Alert, Button, Spin } from '@arco-design/web-react'
import { lazy, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router-dom'
import { DeferredContent } from '../../components/common/DeferredContent'
import { PageHeading } from '../../components/common/PageHeading'
import { IconRefresh } from '../../components/icons'
import { useLiveQuery } from '../../hooks/useLiveQuery'
import { getScheduleCalendar } from '../../services/schedule-calendar'
import { useAuthStore } from '../../stores/auth'
import { canWrite } from '../../utils/permissions'
import type { RuleTrial } from './useRuleTrial'
import { CalendarAgenda } from './CalendarAgenda'
import { CalendarExport } from './CalendarExport'
import { CalendarNotices } from './CalendarNotices'
import { CalendarToolbar } from './CalendarToolbar'
import { ScheduleGrid } from './ScheduleGrid'
import { calendarRows } from './calendar'
import { calendarQuery, calendarParams, type CalendarChange } from './calendar-query'
import { calendarScope } from './calendar-scope'

const RuleTrialDrawer = lazy(() => import('./RuleTrialDrawer'))
const noEvents = new Set<string>()

export default function ScheduleCalendarPage() {
  const { t } = useTranslation()
  const [trial, setTrial] = useState<RuleTrial>()
  const writable = useAuthStore((state) => canWrite(state.user))
  const [params, setParams] = useSearchParams()
  const { offset, taskId, single } = calendarQuery(params)
  const requestId = single ? taskId : undefined
  const request = useMemo(() => ({ offset, days: 7, taskId: requestId }), [offset, requestId])
  const {
    result: data,
    loading,
    error,
    refresh,
  } = useLiveQuery(request, getScheduleCalendar, noEvents, t('calendar.loadFailed'))
  const rows = useMemo(() => (data ? calendarRows(data) : []), [data])
  const scope = useMemo(() => data && calendarScope(data, rows, params), [data, rows, params])
  const change: CalendarChange = (values) =>
    setParams(calendarParams(params, values), { replace: true })
  const reset = () =>
    setParams(calendarParams(new URLSearchParams(), { offset }), { replace: true })
  return (
    <div className="bx-page">
      <PageHeading title={t('menu.scheduleCalendar')}>
        <Button
          icon={<IconRefresh />}
          title={t('common.refresh')}
          aria-label={t('common.refresh')}
          loading={loading}
          onClick={refresh}
        >
          <span className="bx-calendar-action-text">{t('common.refresh')}</span>
        </Button>
        <CalendarExport data={loading ? undefined : data} scope={scope} />
      </PageHeading>
      {error && (
        <Alert
          type="error"
          content={error}
          action={<Button onClick={refresh}>{t('common.retry')}</Button>}
        />
      )}
      {loading && !data && <Spin tip={t('common.loading')} />}
      {data && scope && (
        <>
          {scope.invalid ? (
            <Alert
              type="warning"
              content={t('calendar.invalidFilter')}
              action={<Button onClick={reset}>{t('common.reset')}</Button>}
            />
          ) : (
            <>
              <section className="bx-panel">
                <CalendarToolbar
                  data={data}
                  query={scope.query}
                  counts={scope.counts}
                  filtered={scope.filtered}
                  change={change}
                  reset={reset}
                />
                <CalendarNotices data={data} query={scope.query} change={change} />
                {scope.matching.length > 0 && (
                  <ScheduleGrid
                    dates={data.dates}
                    generatedAt={data.generatedAt}
                    timeZone={data.timeZone}
                    rows={scope.matching}
                    selection={scope.selection}
                    onSelect={(range) =>
                      change({ date: range?.date, hour: range?.hour, span: range?.span })
                    }
                  />
                )}
              </section>
              <CalendarAgenda
                rows={scope.visible}
                allRows={rows}
                generatedAt={data.generatedAt}
                selection={scope.selection}
                page={scope.query.page}
                change={change}
                onPreview={
                  writable && !loading
                    ? (row) => setTrial({ source: data, row, offset, single })
                    : undefined
                }
                empty={t('calendar.' + scope.empty)}
              />
            </>
          )}
        </>
      )}
      {trial && writable && (
        <DeferredContent>
          <RuleTrialDrawer
            trial={trial}
            onCancel={() => setTrial(undefined)}
            onRefresh={() => {
              setTrial(undefined)
              refresh()
            }}
          />
        </DeferredContent>
      )}
    </div>
  )
}

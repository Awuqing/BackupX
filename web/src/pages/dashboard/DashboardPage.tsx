import { Alert, Button } from '@arco-design/web-react'
import { useRef, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router-dom'
import { FilterTabs } from '../../components/common/FilterTabs'
import { PageHeading } from '../../components/common/PageHeading'
import {
  IconCheckCircle,
  IconHistory,
  IconList,
  IconRefresh,
  IconStorage,
} from '../../components/icons'
import { useAuthStore } from '../../stores/auth'
import { formatBytes, formatDateTime } from '../../utils/format'
import { canWrite } from '../../utils/permissions'
import { ProtectionPanel, RecentPanel, UpcomingPanel } from './ActivityPanels'
import { BackupTrend } from './BackupTrend'
import { DistributionPanels } from './DistributionPanels'
import { ClusterPanel, CompliancePanel, PerformancePanel } from './HealthPanels'
import { recordRange, summarizeTimeline } from './overview'
import { useDashboardData } from './useDashboardData'
import './dashboard.css'

const ranges = [7, 14, 30]

function Metric({
  label,
  value,
  detail,
  icon,
  to,
  alert,
}: {
  label: string
  value: string | number
  detail: string
  icon: ReactNode
  to?: string
  alert?: boolean
}) {
  const body = (
    <>
      <span>
        {icon}
        {label}
      </span>
      <span className={alert ? 'is-critical' : ''}>{value}</span>
      <span className="bx-muted">{detail}</span>
    </>
  )
  return to ? <Link to={to}>{body}</Link> : <div>{body}</div>
}

export function DashboardPage() {
  const { t } = useTranslation()
  const writable = useAuthStore((state) => canWrite(state.user))
  const [params, setParams] = useSearchParams()
  const days = ranges.find((range) => range === Number(params.get('days'))) ?? 14
  const panel = params.get('panel') || 'sla'
  const health = useRef<HTMLElement>(null)
  const { stats, tasks, timeline, sla, cluster, loading, failed, refresh, revision } =
    useDashboardData(days)
  const points = timeline.data
  const summary = points?.length ? summarizeTimeline(points) : undefined
  const range = points?.length
    ? recordRange(points[0].date, points[points.length - 1].date)
    : undefined
  const rate = summary?.rate
  const rateText =
    rate == null ? '—' : rate > 0.999 && rate < 1 ? '>99.9%' : (rate * 100).toFixed(1) + '%'

  function select(key: string, value: string) {
    const next = new URLSearchParams(params)
    next.set(key, value)
    setParams(next, { replace: true })
  }

  function inspect(value: string) {
    select('panel', value)
    health.current?.focus({ preventScroll: true })
    health.current?.scrollIntoView?.({ block: 'start' })
  }

  return (
    <div className="bx-page bx-dashboard">
      <PageHeading
        title={t('dashboard.overview')}
        description={
          stats.updatedAt
            ? t('dashboard.updated', { time: formatDateTime(new Date(stats.updatedAt)).slice(-8) })
            : stats.loading
              ? t('common.loading')
              : t('dashboard.unavailable')
        }
      >
        <div className="bx-period" role="group" aria-label={t('dashboard.trendRange')}>
          {ranges.map((value) => (
            <button
              type="button"
              key={value}
              aria-pressed={days === value}
              onClick={() => select('days', String(value))}
            >
              {t('dashboard.days', { count: value })}
            </button>
          ))}
        </div>
        <Button icon={<IconRefresh />} onClick={refresh} loading={loading}>
          {t('common.refresh')}
        </Button>
      </PageHeading>
      {failed && (
        <Alert
          type="warning"
          content={t('dashboard.partial')}
          action={
            <Button size="small" onClick={refresh}>
              {t('common.retry')}
            </Button>
          }
        />
      )}
      {writable && stats.data?.totalTasks === 0 && (
        <aside className="bx-panel bx-tools">
          {t('dashboard.firstTask')}
          <Link to="/storage-targets" className="bx-link">
            {t('dashboard.setupStorage')}
          </Link>
          <Link to="/backup/tasks" className="bx-link">
            {t('dashboard.setupTask')}
          </Link>
        </aside>
      )}
      <div className="bx-panel bx-metrics">
        <Metric
          icon={<IconList />}
          label={t('dashboard.activeOnly')}
          value={stats.data?.enabledTasks ?? '—'}
          to="/backup/tasks?view=enabled"
          detail={stats.data ? t('dashboard.enabledCount', { total: stats.data.totalTasks }) : '—'}
        />
        <Metric
          icon={<IconCheckCircle />}
          label={t('dashboard.successRate')}
          value={rateText}
          to={range && range + '&status=success'}
          detail={summary ? t('dashboard.completedCount', { days, count: summary.completed }) : '—'}
        />
        <Metric
          icon={<IconHistory />}
          label={t('dashboard.failedRecords')}
          value={summary?.failed ?? '—'}
          to={range && range + '&status=failed'}
          alert={!!summary?.failed}
          detail={t('dashboard.failedHint', { days })}
        />
        <Metric
          icon={<IconStorage />}
          label={t('dashboard.files')}
          value={stats.data ? formatBytes(stats.data.totalBackupBytes) : '—'}
          to="/backup/records"
          detail={stats.data ? t('dashboard.allRecords', { count: stats.data.totalRecords }) : '—'}
        />
      </div>
      <div className="bx-dashboard-grid">
        <BackupTrend points={points} failed={timeline.failed} />
        <ProtectionPanel
          tasks={tasks.data}
          violated={sla.data?.violated}
          offline={cluster.data?.offlineNodes}
          onInspect={inspect}
        />
        <RecentPanel items={stats.data?.recentRecords} failed={stats.failed} />
        <UpcomingPanel tasks={tasks.data} failed={tasks.failed} now={tasks.updatedAt ?? 0} />
      </div>
      <section
        className="bx-panel bx-health"
        ref={health}
        tabIndex={-1}
        aria-label={t('dashboard.health')}
      >
        <FilterTabs
          label={t('dashboard.health')}
          value={panel}
          options={[
            { value: 'sla', label: t('dashboard.slaPanel'), count: sla.data?.violated },
            { value: 'nodes', label: t('dashboard.nodePanel'), count: cluster.data?.totalNodes },
            { value: 'performance', label: t('dashboard.perfPanel') },
          ]}
          onChange={(value) => select('panel', value)}
        />
        {panel === 'nodes' ? (
          <ClusterPanel data={cluster.data} failed={cluster.failed} />
        ) : panel === 'performance' ? (
          <PerformancePanel revision={revision} refresh={refresh} />
        ) : (
          <CompliancePanel data={sla.data} failed={sla.failed} />
        )}
      </section>
      <DistributionPanels
        tasks={tasks.data}
        localNodeId={cluster.data?.nodes.find((node) => node.isLocal)?.id}
        usage={stats.data?.storageUsage}
        tasksFailed={tasks.failed}
        statsFailed={stats.failed}
      />
    </div>
  )
}

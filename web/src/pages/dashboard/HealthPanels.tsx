import { Table, Tag } from '@arco-design/web-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import type {
  ClusterNodeSummary,
  ClusterOverview,
  NodePerformance,
  SLAComplianceReport,
  SLAViolation,
} from '../../types/dashboard'
import { formatBytes, formatDateTime } from '../../utils/format'
import { displayRate } from './overview'
import { useNodePerformance } from './useDashboardData'

function healthColumn<T>(title: string, content: (item: T) => ReactNode, main = false) {
  return {
    title,
    className: main ? 'bx-row-main' : undefined,
    render: (_: unknown, item: T) => (
      <div className="bx-stack">
        {!main && <span className="bx-mobile-label">{title}</span>}
        {content(item)}
      </div>
    ),
  }
}

function Placeholder({ failed }: { failed: boolean }) {
  const { t } = useTranslation()
  return (
    <div className="bx-tools bx-muted">
      {failed ? t('dashboard.unavailable') : t('common.loading')}
    </div>
  )
}

export function CompliancePanel({ data, failed }: { data?: SLAComplianceReport; failed: boolean }) {
  const { t } = useTranslation()
  if (!data) return <Placeholder failed={failed} />
  const column = healthColumn<SLAViolation>
  return (
    <>
      <div className="bx-tools">
        {data.totalTasksWithSla > 0 ? (
          <>
            <Tag color="green">
              {t('dashboard.slaCount', {
                compliant: data.compliant,
                total: data.totalTasksWithSla,
              })}{' '}
              · {displayRate(data.coverageRate)}
            </Tag>
            <Tag color={data.violated ? 'red' : 'gray'}>
              {t('dashboard.violated', { count: data.violated })}
            </Tag>
            {data.violated === 0 && <span>{t('dashboard.slaOk')}</span>}
          </>
        ) : (
          <span className="bx-muted">{t('dashboard.slaEmpty')}</span>
        )}
        <Link className="bx-link" to="/backup/tasks?protection=noRpo">
          {t('dashboard.noRpo')}
        </Link>
      </div>
      {data.violations.length > 0 && (
        <Table<SLAViolation>
          className="bx-data-table"
          rowKey="taskId"
          border={false}
          data={data.violations}
          pagination={data.violations.length > 10 ? { pageSize: 10 } : false}
          columns={[
            column(
              t('records.taskName'),
              (item) => (
                <Link className="bx-link" to={'/backup/tasks?taskId=' + item.taskId}>
                  {item.taskName}
                </Link>
              ),
              true,
            ),
            column(
              t('dashboard.node'),
              (item) => item.nodeName || (item.nodeId ? '#' + item.nodeId : t('dashboard.master')),
            ),
            column('RPO', (item) => t('dashboard.hours', { hours: item.slaHoursRpo })),
            column(t('dashboard.lastSuccess'), (item) => (
              <Link className="bx-link" to={'/backup/records?taskId=' + item.taskId}>
                {item.neverSucceeded ? t('dashboard.never') : formatDateTime(item.lastSuccessAt)}
              </Link>
            )),
            column(t('dashboard.elapsed'), (item) =>
              t('dashboard.hours', { hours: item.hoursSinceLastSuccess }),
            ),
          ]}
        />
      )}
    </>
  )
}

export function ClusterPanel({ data, failed }: { data?: ClusterOverview; failed: boolean }) {
  const { t } = useTranslation()
  if (!data) return <Placeholder failed={failed} />
  const column = healthColumn<ClusterNodeSummary>
  return (
    <>
      <div className="bx-tools">
        <span>
          {t('dashboard.nodeCount', { online: data.onlineNodes, total: data.totalNodes })}
        </span>
        <Tag color={data.outdatedAgents ? 'orange' : 'gray'}>
          {t('dashboard.oldCount', { count: data.outdatedAgents })}
        </Tag>
        {data.masterVersion && <span className="bx-muted">Master {data.masterVersion}</span>}
        <Link className="bx-link" to="/nodes">
          {t('menu.nodes')}
        </Link>
      </div>
      <Table<ClusterNodeSummary>
        className="bx-data-table"
        rowKey="id"
        border={false}
        data={data.nodes}
        pagination={data.nodes.length > 10 ? { pageSize: 10 } : false}
        columns={[
          column(
            t('dashboard.node'),
            (item) => (
              <>
                <Link className="bx-link" to={'/nodes?nodeId=' + item.id}>
                  {item.name}
                </Link>
                <span className="bx-muted">{item.hostname}</span>
              </>
            ),
            true,
          ),
          column(t('common.status'), (item) => (
            <Tag color={item.status === 'online' ? 'green' : 'red'}>
              {t(item.status === 'online' ? 'dashboard.onlineStatus' : 'dashboard.offlineStatus')}
            </Tag>
          )),
          column(t('dashboard.agentVersion'), (item) =>
            item.isLocal ? (
              t('dashboard.master')
            ) : (
              <>
                {item.agentVersion || '—'}{' '}
                <Tag color={item.versionStatus === 'outdated' ? 'orange' : 'gray'}>
                  {t(
                    item.versionStatus === 'unknown'
                      ? 'common.unknown'
                      : 'dashboard.' + item.versionStatus,
                  )}
                </Tag>
              </>
            ),
          ),
          column(t('menu.backupTasks'), (item) => (
            <Link className="bx-link" to={'/backup/tasks?nodeId=' + item.id}>
              {item.taskCount}
            </Link>
          )),
          column(t('dashboard.lastSeen'), (item) => formatDateTime(item.lastSeen)),
        ]}
      />
    </>
  )
}

export function PerformancePanel({ revision, refresh }: { revision: number; refresh: () => void }) {
  const { t } = useTranslation()
  const { data, failed } = useNodePerformance(revision)
  if (!data)
    return (
      <div className="bx-actions">
        <Placeholder failed={failed} />
        {failed && (
          <button type="button" className="bx-link" onClick={refresh}>
            {t('common.retry')}
          </button>
        )}
      </div>
    )
  const column = healthColumn<NodePerformance>
  return (
    <>
      <div className="bx-tools bx-muted">{t('dashboard.perfHint')}</div>
      <Table<NodePerformance>
        className="bx-data-table"
        rowKey="nodeId"
        border={false}
        data={data}
        pagination={data.length > 10 ? { pageSize: 10 } : false}
        columns={[
          column(
            t('dashboard.node'),
            (item) => (
              <>
                {item.nodeName}
                {item.isLocal && <Tag>{t('dashboard.master')}</Tag>}
              </>
            ),
            true,
          ),
          column(t('dashboard.runs'), (item) => item.totalRuns),
          column(t('records.statusSuccess'), (item) => item.successRuns),
          column(t('records.statusFailed'), (item) => item.failedRuns),
          column(t('dashboard.successRate'), (item) => {
            const completed = item.successRuns + item.failedRuns
            return displayRate(completed ? item.successRuns / completed : null)
          }),
          column(t('dashboard.averageDuration'), (item) =>
            item.successRuns
              ? t('records.seconds', { count: Math.round(item.avgDurationSecs) })
              : '—',
          ),
          column(t('dashboard.size'), (item) => formatBytes(item.totalBytes)),
        ]}
      />
    </>
  )
}

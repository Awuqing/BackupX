import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import type { BackupTaskSummary } from '../../types/backup-tasks'
import type { DashboardStorageUsageItem } from '../../types/dashboard'
import { getBackupTaskTypeLabel } from '../../components/backup-tasks/field-config'
import { formatBytes, formatPercent } from '../../utils/format'
import './distribution.css'

interface Entry {
  label: string
  to: string
  amount: number
}

function Distribution({
  title,
  items,
  bytes = false,
  failed,
}: {
  title: string
  items?: Entry[]
  bytes?: boolean
  failed: boolean
}) {
  const { t } = useTranslation()
  const [expanded, setExpanded] = useState(false)
  const sorted = items
    ?.slice()
    .sort((a, b) => b.amount - a.amount || a.label.localeCompare(b.label))
  const total = sorted?.reduce((value, item) => value + item.amount, 0) ?? 0
  return (
    <section className="bx-panel">
      <header className="bx-panel-heading">
        <h2>{title}</h2>
      </header>
      <div className="bx-distribution">
        {sorted?.length ? (
          (expanded ? sorted : sorted.slice(0, 5)).map(({ label, to, amount }) => {
            const fraction = total ? amount / total : 0
            return (
              <Link key={to} to={to}>
                <span title={label}>{label}</span>{' '}
                <span>{bytes ? formatBytes(amount) : amount}</span>{' '}
                <span className="bx-muted">{formatPercent(fraction)}</span>
                <span aria-hidden="true">
                  <i style={{ width: fraction * 100 + '%' }} />
                </span>
              </Link>
            )
          })
        ) : (
          <div className="bx-muted">
            {failed
              ? t('dashboard.unavailable')
              : sorted
                ? t('common.noData')
                : t('common.loading')}
          </div>
        )}
        {sorted && sorted.length > 5 && (
          <button
            className="bx-link"
            type="button"
            aria-expanded={expanded}
            onClick={() => setExpanded(!expanded)}
          >
            {expanded ? t('dashboard.less') : t('dashboard.showAll', { count: sorted.length })}
          </button>
        )}
        {bytes && !!total && <div className="bx-muted">{t('dashboard.storageNote')}</div>}
      </div>
    </section>
  )
}

export function DistributionPanels({
  tasks,
  usage,
  localNodeId = 0,
  tasksFailed,
  statsFailed,
}: {
  tasks?: BackupTaskSummary[]
  localNodeId?: number
  usage?: DashboardStorageUsageItem[]
  tasksFailed: boolean
  statsFailed: boolean
}) {
  const { t } = useTranslation()
  // 复用已请求的任务摘要，不额外查询历史记录来统计任务分布。
  const types = new Map<string, Entry>()
  const nodes = new Map<string, Entry>()
  function count(group: Map<string, Entry>, to: string, label: string) {
    const entry = group.get(to)
    if (entry) entry.amount++
    else group.set(to, { label, to, amount: 1 })
  }
  for (const task of tasks ?? []) {
    count(
      types,
      '/backup/tasks?type=' + encodeURIComponent(task.type),
      task.type === 'file' ? t('dashboard.file') : getBackupTaskTypeLabel(task.type, t),
    )
    if (task.nodePoolTag) {
      count(
        nodes,
        '/backup/tasks?nodePool=' + encodeURIComponent(task.nodePoolTag),
        t('dashboard.pool') + ' · ' + task.nodePoolTag,
      )
    } else {
      const id = task.nodeId || localNodeId
      count(
        nodes,
        '/backup/tasks?nodeId=' + id,
        id === localNodeId ? t('dashboard.master') : task.nodeName || '#' + id,
      )
    }
  }
  return (
    <div className="bx-distributions">
      <Distribution
        title={t('dashboard.byTarget')}
        bytes
        failed={statsFailed}
        items={usage?.map((target) => ({
          label: target.targetName || t('dashboard.targetFallback', { id: target.storageTargetId }),
          to: '/storage-targets?storageTargetId=' + target.storageTargetId,
          amount: target.totalSize,
        }))}
      />
      <Distribution
        title={t('dashboard.byType')}
        items={tasks && Array.from(types.values())}
        failed={tasksFailed}
      />
      <Distribution
        title={t('dashboard.byNode')}
        items={tasks && Array.from(nodes.values())}
        failed={tasksFailed}
      />
    </div>
  )
}

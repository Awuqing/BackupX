import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import {
  Alert,
  Button,
  Empty,
  Input,
  Message,
  Select,
  Table,
  Tag,
  Tooltip,
} from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router-dom'
import { IconPlus, IconRefresh, IconSearch } from '../../components/icons'
import { PageHeading } from '../../components/common/PageHeading'
import { FilterTabs } from '../../components/common/FilterTabs'
import type { NodeSummary } from '../../types/nodes'
import { listNodes } from '../../services/nodes'
import { fetchSystemInfo } from '../../services/system'
import { useAuthStore } from '../../stores/auth'
import { isAdmin } from '../../utils/permissions'
import { resolveErrorMessage } from '../../utils/error'
import { formatDateTime } from '../../utils/format'
import type { UserInfo } from '../../services/auth'
import i18n from '../../i18n'
import { NodeRemovalDialog } from './NodeRemovalDialog'
import { RotateNodeTokenDialog } from './RotateNodeTokenDialog'
import { AgentInstallWizard } from './AgentInstallWizard'
import { EditNodeModal, NodeActions } from './NodeActions'
import { filterNodes, nodeHealth, nodeLabels } from './node-filters'
import './nodes.css'

export function canManageNodes(user: UserInfo | null | undefined): boolean {
  return isAdmin(user)
}

export function formatQueueAge(seconds?: number): string {
  if (!seconds || seconds <= 0) return '-'
  if (seconds < 60) return `${seconds}s`
  if (seconds < 3600) return `${Math.floor(seconds / 60)}m`
  return `${Math.floor(seconds / 3600)}h`
}

const healthLabels = {
  offline: { key: 'offline', badgeStatus: 'default', tagColor: 'gray' },
  unknown: { key: 'unknown', badgeStatus: 'default', tagColor: 'gray' },
  degraded: { key: 'issue', badgeStatus: 'warning', tagColor: 'orangered' },
  healthy: { key: 'healthy', badgeStatus: 'success', tagColor: 'green' },
} as const

export function getNodeHealthView(node: NodeSummary) {
  const status = nodeHealth(node)
  const { key, badgeStatus, tagColor } = healthLabels[status]
  return {
    text: i18n.t('nodes.' + key),
    badgeStatus,
    tagColor,
    tooltip:
      status === 'degraded' && node.lastError ? node.lastError : i18n.t('nodes.' + status + 'Hint'),
  }
}

function nodeColumn(title: string, content: (node: NodeSummary) => ReactNode, className?: string) {
  return {
    title,
    className,
    render: (_: unknown, node: NodeSummary) => (
      <div className="bx-stack">
        {!className && <span className="bx-mobile-label">{title}</span>}
        {content(node)}
      </div>
    ),
  }
}

export default function NodesPage() {
  const { t } = useTranslation()
  const [params, setParams] = useSearchParams()
  const [nodes, setNodes] = useState<NodeSummary[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const active = useRef<AbortController>()
  const manageable = canManageNodes(useAuthStore((state) => state.user))
  const [removal, setRemoval] = useState<number>()
  const [rotateNode, setRotateNode] = useState<NodeSummary>()
  const [editNode, setEditNode] = useState<NodeSummary>()
  const [wizardVisible, setWizardVisible] = useState(false)
  const [wizardFixedNode, setWizardFixedNode] = useState<{ id: number; name: string }>()
  const [masterVersion, setMasterVersion] = useState<string | null>(null)
  const { items, counts, view } = filterNodes(nodes, params)
  const labels = [...new Set(nodes.flatMap(nodeLabels))]
  const direct = params.get('nodeId')
  const selectedNode = nodes.find((node) => String(node.id) === direct)
  const hasFilters = Boolean(direct || view !== 'all' || params.get('q') || params.get('tag'))

  const fetchNodes = useCallback(async () => {
    active.current?.abort()
    const controller = new AbortController()
    active.current = controller
    setLoading(true)
    try {
      const data = await listNodes(controller.signal)
      if (!controller.signal.aborted) {
        setNodes(data)
        setError('')
      }
    } catch (cause) {
      if (!controller.signal.aborted) setError(resolveErrorMessage(cause, t('nodes.failed')))
    } finally {
      if (!controller.signal.aborted) setLoading(false)
    }
  }, [t])

  useEffect(() => {
    void fetchNodes()
    let current = true
    void fetchSystemInfo()
      .then((info) => {
        if (current) setMasterVersion(info?.version || '')
      })
      .catch(() => {
        if (current) setMasterVersion('')
      })
    return () => {
      current = false
      active.current?.abort()
    }
  }, [fetchNodes])

  function filter(key: string, value?: string) {
    const next = new URLSearchParams(params)
    if (value && !(key === 'view' && value === 'all')) next.set(key, value)
    else next.delete(key)
    setParams(next, { replace: true })
  }

  function openWizard(node?: NodeSummary) {
    setWizardFixedNode(node ? { id: node.id, name: node.name } : undefined)
    setWizardVisible(true)
  }

  const columns = [
    nodeColumn(
      t('nodes.host'),
      (node) => (
        <>
          <div className="bx-actions">
            <span>{node.name}</span>
            {node.isLocal && (
              <Tag color="arcoblue" size="small">
                {t('dashboard.master')}
              </Tag>
            )}
          </div>
          {node.hostname && <span className="bx-muted">{node.hostname}</span>}
          {node.ipAddress && <span className="bx-muted">{node.ipAddress}</span>}
        </>
      ),
      'bx-row-main',
    ),
    nodeColumn(t('nodes.health'), (node) => {
      const health = getNodeHealthView(node)
      return (
        <>
          <Tooltip content={health.tooltip}>
            <Tag size="small" color={health.tagColor}>
              {health.text}
            </Tag>
          </Tooltip>
          <span className="bx-muted">
            {node.lastSeen && !node.lastSeen.startsWith('0001-')
              ? formatDateTime(node.lastSeen)
              : t('nodes.notReported')}
          </span>
          {!!node.queue?.recentFailures && (
            <span className="bx-muted">
              {t('nodes.recent', { count: node.queue.recentFailures })}
            </span>
          )}
          {node.lastError && (
            <details className="bx-node-error">
              <summary>{t('nodes.errorDetail')}</summary>
              <span>{node.lastError}</span>
            </details>
          )}
        </>
      )
    }),
    nodeColumn(t('nodes.platform'), (node) => (
      <>
        <span>{[node.os, node.arch].filter(Boolean).join(' / ') || '—'}</span>
        <span className="bx-muted">
          {node.isLocal ? 'Master' : 'Agent'}{' '}
          {node.agentVersion || (node.isLocal && masterVersion) || '—'}
        </span>
        {!node.isLocal && node.versionStatus === 'outdated' && (
          <Tag color="orange" size="small">
            {t('dashboard.outdated')}
          </Tag>
        )}
      </>
    )),
    nodeColumn(t('nodes.queue'), (node) => {
      const queue = node.queue
      if (node.queueUnavailable || !queue)
        return <span className="bx-muted">{t('dashboard.unavailable')}</span>
      return (
        <>
          <span>
            {queue.depth
              ? t('nodes.queued', { pending: queue.pending, dispatched: queue.dispatched })
              : t('nodes.idle')}
          </span>
          {!!node.runningTasks && (
            <span className="bx-muted">{t('nodes.running', { count: node.runningTasks })}</span>
          )}
          {queue.depth > 0 && (queue.oldestActiveAgeSeconds ?? 0) > 0 && (
            <span className="bx-muted">
              {t('nodes.oldest', { age: formatQueueAge(queue.oldestActiveAgeSeconds) })}
            </span>
          )}
          {queue.timeouts > 0 && (
            <span className="bx-muted">{t('nodes.timeouts', { count: queue.timeouts })}</span>
          )}
        </>
      )
    }),
    nodeColumn(t('nodes.labels'), (node) => {
      const tags = nodeLabels(node)
      return (
        <>
          {tags.length ? (
            <div className="bx-actions">
              {tags.map((label) => (
                <Link
                  className="bx-link"
                  key={label}
                  aria-label={t('nodes.poolTasks', { name: label })}
                  to={'/backup/tasks?nodePool=' + encodeURIComponent(label)}
                >
                  {label}
                </Link>
              ))}
            </div>
          ) : (
            '—'
          )}
          {!!node.maxConcurrent && (
            <span className="bx-muted">{t('nodes.max', { count: node.maxConcurrent })}</span>
          )}
          {node.bandwidthLimit && (
            <span className="bx-muted">
              {t('nodes.bandwidth')} {node.bandwidthLimit}
            </span>
          )}
        </>
      )
    }),
    nodeColumn(
      t('common.actions'),
      (node) => (
        <div className="bx-actions">
          <Link className="bx-link" to={'/backup/tasks?nodeId=' + node.id}>
            {t('nodes.boundTasks')}
          </Link>
          {manageable && (
            <NodeActions
              node={node}
              onEdit={() => setEditNode(node)}
              onInstall={() => openWizard(node)}
              onRotate={() => setRotateNode(node)}
              onDelete={() => setRemoval(node.id)}
            />
          )}
        </div>
      ),
      'bx-row-actions',
    ),
  ]
  return (
    <div className="bx-page">
      <PageHeading title={t('menu.nodes')} description={t('nodes.description')}>
        <Button icon={<IconRefresh />} loading={loading} onClick={() => void fetchNodes()}>
          {t('common.refresh')}
        </Button>
        {manageable && (
          <Button type="primary" icon={<IconPlus />} onClick={() => openWizard()}>
            {t('nodes.add')}
          </Button>
        )}
      </PageHeading>
      {error && (
        <Alert
          type="error"
          content={error}
          action={<Button onClick={() => void fetchNodes()}>{t('common.retry')}</Button>}
        />
      )}
      {nodes.some((node) => node.queueUnavailable) && (
        <Alert type="warning" content={t('nodes.partial')} />
      )}
      <section className="bx-panel">
        <FilterTabs
          label={t('nodes.statusFilter')}
          value={view}
          options={counts.map(({ value, count }) => ({ value, count, label: t('nodes.' + value) }))}
          onChange={(value) => filter('view', value)}
        />
        <div className="bx-tools">
          <div className="bx-search-field">
            <Input
              allowClear
              prefix={<IconSearch />}
              aria-label={t('nodes.search')}
              placeholder={t('nodes.search')}
              value={params.get('q') || ''}
              onChange={(value) => filter('q', value)}
            />
          </div>
          <Select
            aria-label={t('nodes.allLabels')}
            placeholder={t('nodes.allLabels')}
            value={params.get('tag') || undefined}
            allowClear
            showSearch
            style={{ width: 160 }}
            options={labels.map((value) => ({ value, label: value }))}
            onChange={(value) => filter('tag', value)}
          />
          {direct && (
            <Tag closable onClose={() => filter('nodeId')}>
              {selectedNode?.name || '#' + direct}
            </Tag>
          )}
          {hasFilters && (
            <Button type="text" onClick={() => setParams({}, { replace: true })}>
              {t('common.reset')}
            </Button>
          )}
          {masterVersion && (
            <span className="bx-node-version bx-muted">Master {masterVersion}</span>
          )}
        </div>
        {(!error || !!nodes.length) && (
          <Table<NodeSummary>
            key={params.toString()}
            className="bx-data-table"
            border={false}
            rowKey="id"
            columns={columns}
            data={items}
            loading={loading}
            pagination={items.length > 10 ? { pageSize: 10 } : false}
            noDataElement={<Empty description={t(hasFilters ? 'nodes.none' : 'nodes.empty')} />}
          />
        )}
      </section>
      {manageable && (
        <>
          {editNode && (
            <EditNodeModal
              node={editNode}
              onCancel={() => setEditNode(undefined)}
              onSaved={() => {
                setEditNode(undefined)
                void fetchNodes()
              }}
            />
          )}
          {removal != null && (
            <NodeRemovalDialog
              key={removal}
              id={removal}
              onClose={() => setRemoval(undefined)}
              onDeleted={() => {
                setRemoval(undefined)
                Message.success(t('nodes.deleted'))
                if (direct === String(removal)) filter('nodeId')
                void fetchNodes()
              }}
            />
          )}
          {rotateNode && (
            <RotateNodeTokenDialog node={rotateNode} close={() => setRotateNode(undefined)} />
          )}
          {wizardVisible && (
            <AgentInstallWizard
              visible
              onClose={() => setWizardVisible(false)}
              onSuccess={fetchNodes}
              masterVersion={masterVersion}
              fixedNode={wizardFixedNode}
            />
          )}
        </>
      )}
    </div>
  )
}

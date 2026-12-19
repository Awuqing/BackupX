import type { NodeSummary } from '../../types/nodes'

export const nodeViews = ['all', 'offline', 'degraded', 'pending', 'outdated'] as const
export type NodeView = (typeof nodeViews)[number]

export function nodeLabels(node: NodeSummary) {
  return [
    ...new Set(
      (node.labels || '')
        .split(',')
        .map((label) => label.trim())
        .filter(Boolean),
    ),
  ]
}

export function nodeHealth(node: NodeSummary) {
  if (node.status !== 'online' || node.health === 'offline') return 'offline'
  if (node.queueUnavailable || node.health === 'unknown') return 'unknown'
  if (node.health === 'degraded') return 'degraded'
  // 老版本只提供累计值。新版本保留历史故障说明，用最近 24 小时的失败数判断当前健康。
  const degraded = node.queue?.recentFailures ?? (node.queue?.timeouts || node.lastError)
  return degraded ? 'degraded' : 'healthy'
}

export function matchesNodeView(node: NodeSummary, view: NodeView) {
  switch (view) {
    case 'degraded':
    case 'offline':
      return nodeHealth(node) === view
    case 'pending':
      return !node.queueUnavailable && (node.queue?.pending ?? 0) > 0
    case 'outdated':
      return !node.isLocal && node.versionStatus === 'outdated'
    default:
      return true
  }
}

export function filterNodes(nodes: NodeSummary[], params: URLSearchParams) {
  const id = params.get('nodeId')
  const query = params.get('q')?.trim().toLowerCase()
  const tag = params.get('tag')
  const scope = nodes.filter((node) => {
    if (id && id !== String(node.id)) return false
    if (tag && !nodeLabels(node).includes(tag)) return false
    return (
      !query ||
      [
        node.name,
        node.hostname,
        node.ipAddress,
        node.labels,
        node.os,
        node.arch,
        node.agentVersion,
      ].some((value) => value?.toLowerCase().includes(query))
    )
  })
  const view = nodeViews.find((option) => option === params.get('view')) ?? 'all'
  return {
    view,
    items: scope.filter((node) => matchesNodeView(node, view)),
    counts: nodeViews.map((value) => ({
      value,
      count: scope.filter((node) => matchesNodeView(node, value)).length,
    })),
  }
}

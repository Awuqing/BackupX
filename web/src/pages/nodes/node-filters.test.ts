import { expect, it } from 'vitest'
import type { NodeSummary } from '../../types/nodes'
import { filterNodes, nodeHealth, nodeLabels } from './node-filters'

const queue = { pending: 0, dispatched: 0, depth: 0, timeouts: 1, recentFailures: 0 }
const base = {
  hostname: '',
  ipAddress: '',
  isLocal: false,
  os: '',
  arch: '',
  agentVersion: '',
  lastSeen: '',
  createdAt: '',
}
const nodes: NodeSummary[] = [
  { ...base, id: 1, name: 'Master', status: 'online', isLocal: true, versionStatus: 'outdated' },
  {
    ...base,
    id: 2,
    name: 'Edge',
    hostname: 'east-01',
    ipAddress: '192.0.2.1',
    status: 'online',
    labels: ' prod, east,prod',
    queue,
    lastError: 'historical',
  },
  {
    ...base,
    id: 3,
    name: 'Test',
    status: 'offline',
    versionStatus: 'outdated',
    labels: 'prod,blue',
  },
  {
    ...base,
    id: 4,
    name: 'Remote',
    status: 'online',
    labels: 'prod',
    queue: { ...queue, pending: 2, recentFailures: 1 },
  },
]
const select = (params: string) => filterNodes(nodes, new URLSearchParams(params))

it('preserves a direct link and computes node counters before the status filter', () => {
  expect(select('nodeId=2').items).toEqual([nodes[1]])
  expect(select('q=EAST-01').items).toEqual([nodes[1]])
  expect(select('q=192.0.2').items).toEqual([nodes[1]])
  expect(nodeLabels(nodes[1])).toEqual(['prod', 'east'])
  const result = select('tag=prod&view=pending')
  expect(result.items).toEqual([nodes[3]])
  expect(result.counts.map((item) => item.count)).toEqual([3, 1, 1, 1, 1])
  expect(select('view=outdated').items).toEqual([nodes[2]])
  expect(select('view=invalid').items).toEqual(nodes)
})

it('does not alert forever for historical failures or hide missing data', () => {
  expect(nodeHealth(nodes[1])).toBe('healthy')
  expect(nodeHealth({ ...nodes[1], queueUnavailable: true })).toBe('unknown')
  expect(nodeHealth({ ...nodes[1], queue: undefined })).toBe('degraded')
  expect(nodeHealth({ ...nodes[2], queueUnavailable: true })).toBe('offline')
})

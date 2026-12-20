import { cleanup, fireEvent, screen, render } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, vi, expect, it } from 'vitest'
import '../../i18n'
import NodesPage from './NodesPage'
import { useAuthStore } from '../../stores/auth'
import { listNodes, previewNodeRemoval, deleteNode } from '../../services/nodes'
import type { NodeSummary } from '../../types/nodes'

vi.mock('../../services/nodes', () => ({
  listNodes: vi.fn(),
  previewNodeRemoval: vi.fn(),
  deleteNode: vi.fn(),
  batchCreateNodes: vi.fn(),
  createInstallToken: vi.fn(),
}))
vi.mock('../../services/system', () => ({ fetchSystemInfo: async () => ({ version: 'v2.6.0' }) }))

const master: NodeSummary = {
  id: 1,
  name: 'Master A',
  isLocal: true,
  agentVersion: 'v2.6.0',
  status: 'online',
  hostname: 'master',
  ipAddress: '127.0.0.1',
  os: 'linux',
  arch: 'arm64',
  lastSeen: '',
  createdAt: '',
}
const edge: NodeSummary = {
  ...master,
  id: 2,
  name: 'Edge 02',
  isLocal: false,
  labels: 'db & files',
  status: 'offline',
  health: 'offline',
  versionStatus: 'outdated',
  agentVersion: 'v2.5.0',
}

beforeEach(() => {
  vi.mocked(listNodes).mockResolvedValue([master, edge])
})
afterEach(() => {
  cleanup()
  useAuthStore.setState({ user: null })
  vi.resetAllMocks()
})
function view(role: string, params = '') {
  useAuthStore.setState({ user: { id: 1, role, username: 'demo', displayName: 'Demo' } })
  render(
    <MemoryRouter initialEntries={['/nodes' + params]}>
      <NodesPage />
    </MemoryRouter>,
  )
}

it.each(['viewer', 'operator'])(
  'keeps deep links and hides node administration for %s',
  async (role) => {
    view(role, '?nodeId=2')
    const tasks = await screen.findByRole('link', { name: '关联任务' })
    expect(tasks).toHaveAttribute('href', '/backup/tasks?nodeId=2')
    expect(screen.getByRole('link', { name: '查看节点池 db & files 的任务' })).toHaveAttribute(
      'href',
      '/backup/tasks?nodePool=db%20%26%20files',
    )
    expect(screen.queryByText('Master A')).toBeNull()
    expect(screen.queryByRole('button', { name: /更多操作|添加节点/ })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: '刷新' }))
    expect(listNodes).toHaveBeenCalledTimes(2)
    await screen.findByText('待升级')
    expect(screen.queryByText('Master A')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: '重置筛选' }))
    expect(await screen.findByText('Master A')).toBeInTheDocument()
  },
)

it('recovers from an API failure, displays unavailable queues and shows admin controls', async () => {
  vi.mocked(listNodes)
    .mockRejectedValueOnce(new Error('网络中断'))
    .mockResolvedValueOnce([{ ...master, queueUnavailable: true }, edge])
  view('admin')
  expect(await screen.findByText('网络中断')).toBeInTheDocument()
  expect(screen.queryByText('暂无节点数据')).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: '重试' }))
  expect(await screen.findByText('队列未知')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: '添加节点' })).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: /离线 1/ }))
  expect(screen.queryByText('Master A')).toBeNull()
  expect(screen.getByRole('button', { name: 'Edge 02 更多操作' })).toBeInTheDocument()
})

it('checks references before removal and returns from a removed node link to the list', async () => {
  vi.mocked(previewNodeRemoval).mockResolvedValue({
    id: 2,
    name: 'Edge 02',
    isLocal: false,
    canDelete: true,
    taskCount: 0,
    backupCount: 0,
    runningCount: 0,
    restoreCount: 0,
    commandCount: 0,
  })
  vi.mocked(deleteNode).mockResolvedValue(null)
  view('admin', '?nodeId=2')
  fireEvent.click(await screen.findByRole('button', { name: 'Edge 02 更多操作' }))
  fireEvent.click(await screen.findByText('删除'))
  const submit = await screen.findByRole('button', { name: '删除节点' })
  expect(previewNodeRemoval).toHaveBeenCalledWith(2, expect.any(AbortSignal))
  expect(deleteNode).not.toHaveBeenCalled()
  vi.mocked(listNodes).mockResolvedValue([master])
  fireEvent.click(submit)
  expect(await screen.findByText('Master A')).toBeInTheDocument()
  expect(deleteNode).toHaveBeenCalledWith(2, 'Edge 02')
  expect(listNodes).toHaveBeenCalledTimes(2)
})

it('opens deployment options for an existing node without carrying them into new node creation', async () => {
  view('admin')
  fireEvent.click(await screen.findByRole('button', { name: 'Edge 02 更多操作' }))
  fireEvent.click(await screen.findByText('生成安装命令'))
  expect(await screen.findByText('安装模式')).toBeInTheDocument()
  expect(screen.queryByPlaceholderText(/prod-db-01/)).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: '取消' }))
  fireEvent.click(screen.getByRole('button', { name: '添加节点' }))
  expect(await screen.findByPlaceholderText(/prod-db-01/)).toHaveValue('')
  expect(screen.queryByText('安装模式')).toBeNull()
})

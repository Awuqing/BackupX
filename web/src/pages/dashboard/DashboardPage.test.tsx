import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { fetchDashboardCluster, fetchDashboardNodePerformance } from '../../services/dashboard'
import { DashboardPage } from './DashboardPage'

vi.mock('../../services/backup-tasks', () => ({
  listBackupTasks: async () => [
    {
      id: 5,
      name: 'catalog',
      type: 'mysql',
      enabled: true,
      nodeId: 2,
      nodeName: 'worker',
      slaHoursRpo: 24,
      nextBackupAt: '2099-02-20T10:00:00Z',
      nextBackupOutsideWindow: true,
    },
    { id: 8, name: 'archive', type: 'file', enabled: false, nodeId: 2, nodeName: 'worker' },
  ],
}))
vi.mock('../../services/dashboard', () => ({
  fetchDashboardStats: async () => ({
    totalTasks: 2,
    enabledTasks: 1,
    totalRecords: 8,
    totalBackupBytes: 4096,
    recentRecords: [
      {
        id: 91,
        taskId: 5,
        taskName: 'catalog',
        storageTargetName: 'cold',
        status: 'success',
        startedAt: '2026-01-01T06:00:00Z',
        fileSize: 4096,
      },
    ],
    storageUsage: [{ storageTargetId: 3, targetName: 'cold', totalSize: 4096 }],
  }),
  fetchDashboardSLA: async () => ({
    violated: 0,
    compliant: 1,
    totalTasksWithSla: 1,
    coverageRate: 1,
    violations: [],
  }),
  fetchDashboardCluster: vi.fn(async () => ({
    offlineNodes: 1,
    onlineNodes: 0,
    totalNodes: 1,
    outdatedAgents: 0,
    nodes: [
      {
        id: 2,
        name: 'worker',
        hostname: 'worker.host',
        status: 'offline',
        taskCount: 2,
        versionStatus: 'unknown',
      },
    ],
  })),
  fetchDashboardTimeline: async (days: number) =>
    days === 7
      ? [{ date: '2026-01-01', success: 0, failed: 0, total: 1 }]
      : [{ date: '2026-01-01', success: 2, failed: 1, total: 4 }],
  fetchDashboardNodePerformance: vi.fn(async () => []),
}))
afterEach(() => {
  cleanup()
  vi.clearAllMocks()
})

function open() {
  render(
    <MemoryRouter initialEntries={['/dashboard']}>
      <DashboardPage />
    </MemoryRouter>,
  )
}

it('directs users to matching tasks, recent records, targets and individual days', async () => {
  open()
  expect(await screen.findByText('66.7%')).toBeVisible()
  expect(screen.getByRole('link', { name: /未设置定时验证 1/ })).toHaveAttribute(
    'href',
    '/backup/tasks?protection=noVerification',
  )
  expect(screen.getByRole('link', { name: /catalog 窗口外/ })).toHaveAttribute(
    'href',
    '/backup/tasks?taskId=5',
  )
  expect(screen.getByRole('link', { name: /成功 catalog/ })).toHaveAttribute(
    'href',
    '/backup/records?taskId=5&recordId=91',
  )
  expect(screen.getByRole('link', { name: /^cold 4 KB/ })).toHaveAttribute(
    'href',
    '/storage-targets?storageTargetId=3',
  )
  fireEvent.click(screen.getByRole('button', { name: '7 天' }))
  await screen.findByText(/近 7 天 · 已结束 0/)
  expect(screen.queryByText('66.7%')).not.toBeInTheDocument()
})

it('opens the requested panel, deferring the performance query until requested', async () => {
  open()
  fireEvent.click(await screen.findByRole('button', { name: '离线节点 1' }))
  expect(await screen.findByText('worker.host')).toBeVisible()
  expect(fetchDashboardNodePerformance).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', { name: '节点表现' }))
  await screen.findByText(/最近 30 天，成功率按已结束的备份计算/)
  expect(fetchDashboardNodePerformance).toHaveBeenCalledOnce()
})

it('distinguishes unavailable data from a healthy cluster', async () => {
  vi.mocked(fetchDashboardCluster).mockRejectedValueOnce(new Error('offline'))
  open()
  expect(await screen.findByText(/部分数据加载失败/)).toBeVisible()
  expect(screen.getByRole('button', { name: '离线节点 —' })).toBeVisible()
  fireEvent.click(screen.getByRole('button', { name: '重试' }))
  expect(await screen.findByRole('button', { name: '离线节点 1' })).toBeVisible()
})

import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import { useAuthStore } from '../../stores/auth'
import { exportBackupTasks } from '../../services/backup-tasks'
import { BackupTasksPage } from './BackupTasksPage'

vi.mock('../../services/backup-tasks', () => ({
  exportBackupTasks: vi.fn(),
  listBackupTasks: async () => [
    {
      id: 7,
      tags: 'live,finance',
      storageTargetIds: [1, 9],
      name: '订单归档',
      type: 'file',
      enabled: true,
      lastStatus: 'failed',
      verifyEnabled: true,
      verifyCronExpr: '0 4 * * *',
      nextBackupAt: '2026-12-20T02:00:00Z',
      nextVerifyAt: '2026-12-20T04:00:00Z',
      nextBackupOutsideWindow: true,
      slaHoursRpo: 0,
      retentionDays: 7,
      maxBackups: 10,
      storageTargetName: 'Archive',
    },
    {
      id: 8,
      name: '异地文件',
      type: 'file',
      enabled: false,
      lastStatus: 'success',
      tags: 'live',
      storageTargetIds: [2],
      storageTargetName: 'mirror',
      slaHoursRpo: 24,
    },
  ],
}))
vi.mock('../../services/nodes', () => ({ listNodes: async () => [] }))
vi.mock('../../services/storage-targets', () => ({
  listStorageTargets: async () => [{ id: 1, name: 'Archive', enabled: true }],
}))
vi.mock('../../components/backup-tasks/BackupTaskFormDrawer', () => ({
  BackupTaskFormDrawer: () => null,
}))

afterEach(() => {
  cleanup()
  vi.clearAllMocks()
  useAuthStore.setState({ user: null })
})

it('shows the actual last run and verification even without an RPO target', async () => {
  render(
    <MemoryRouter>
      <BackupTasksPage />
    </MemoryRouter>,
  )
  expect(await screen.findByText('订单归档')).toBeInTheDocument()
  expect(screen.getByText('失败')).toBeInTheDocument()
  expect(screen.getByText('定时验证')).toBeInTheDocument()
  expect(screen.getByText('维护窗口外')).toBeInTheDocument()
  expect(screen.getAllByRole('time').map((item) => item.getAttribute('datetime'))).toEqual([
    '2026-12-20T02:00:00Z',
    '2026-12-20T04:00:00Z',
  ])
  expect(screen.getAllByRole('link', { name: '记录' })[0]).toHaveAttribute(
    'href',
    '/backup/records?taskId=7',
  )
  expect(screen.queryByText('任务依赖图')).not.toBeInTheDocument()
})

it('combines tag intersection, secondary storage and protection filters for export', async () => {
  render(
    <MemoryRouter
      initialEntries={[
        '/backup/tasks?storageTargetId=9&tag=live&tag=finance&protection=noRpo&view=failed',
      ]}
    >
      <BackupTasksPage />
    </MemoryRouter>,
  )
  expect(await screen.findByText('订单归档')).toBeInTheDocument()
  expect(screen.queryByText('异地文件')).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: '导出筛选 JSON' }))
  await waitFor(() => expect(exportBackupTasks).toHaveBeenCalledWith([7]))
  fireEvent.click(screen.getByRole('button', { name: '重置筛选' }))
  expect(screen.getByText('异地文件')).toBeInTheDocument()
  expect(screen.queryByText('立即执行')).toBeNull()
})

it('drops batch selection when narrowing the list and prevents an empty export', async () => {
  useAuthStore.setState({ user: { id: 1, username: 'ops', displayName: 'Ops', role: 'operator' } })
  render(
    <MemoryRouter>
      <BackupTasksPage />
    </MemoryRouter>,
  )
  await screen.findByText('订单归档')
  fireEvent.click(screen.getAllByRole('checkbox')[0])
  expect(screen.getByText('批量删除')).toBeInTheDocument()
  fireEvent.change(screen.getByPlaceholderText('任务、节点、存储或标签'), {
    target: { value: 'MIRROR' },
  })
  expect(screen.queryByText('批量删除')).toBeNull()
  expect(screen.queryByText('订单归档')).toBeNull()
  expect(screen.getByText('异地文件')).toBeInTheDocument()
  fireEvent.change(screen.getByPlaceholderText('任务、节点、存储或标签'), {
    target: { value: 'nonexistent' },
  })
  expect(screen.getByRole('button', { name: '导出筛选 JSON' })).toBeDisabled()
})

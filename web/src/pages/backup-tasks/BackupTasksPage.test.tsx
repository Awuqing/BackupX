import { setApplicationLanguage } from '../../i18n'
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import { useAuthStore } from '../../stores/auth'
import { useEventStore } from '../../stores/events'
import { listStorageTargets } from '../../services/storage-targets'
import {
  batchRunTasks,
  batchToggleTasks,
  exportBackupTasks,
  listBackupTasks,
} from '../../services/backup-tasks'
import { BackupTasksPage } from './BackupTasksPage'

vi.mock('../../services/backup-tasks', () => ({
  exportBackupTasks: vi.fn(),
  batchRunTasks: vi.fn(),
  batchToggleTasks: vi.fn(),
  getBackupTask: async () => ({
    id: 7,
    name: '订单归档',
    type: 'file',
    enabled: true,
    lastStatus: 'failed',
    cronExpr: '0 2 * * *',
    nextBackupAt: '2026-12-20T02:00:00Z',
    nextBackupOutsideWindow: true,
    nextVerifyAt: '2026-12-20T04:00:00Z',
    verifyEnabled: true,
    verifyCronExpr: '0 4 * * *',
    sourcePaths: ['/srv/site', '/srv/data'],
    excludePatterns: null,
    dependsOnTaskIds: [8],
    storageTargetIds: [1],
    nodeId: 5,
    nodeName: 'Edge A',
    keepDaily: 4,
    keepWeekly: 2,
    compression: 'gzip',
  }),
  listBackupTasks: vi.fn(async () => [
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
  ]),
}))
vi.mock('../../services/nodes', () => ({ listNodes: async () => [] }))
vi.mock('../../services/storage-targets', () => ({
  testStorageTarget: vi.fn(),
  listStorageTargets: vi.fn(async () => [{ id: 1, name: 'Archive', enabled: true }]),
}))
vi.mock('../../components/backup-tasks/BackupTaskFormDrawer', () => ({
  BackupTaskFormDrawer: () => null,
}))

afterEach(async () => {
  cleanup()
  vi.useRealTimers()
  useEventStore.getState().clear()
  vi.clearAllMocks()
  useAuthStore.setState({ user: null })
  await setApplicationLanguage('zh-CN')
})

it('keeps the filter values when switching to English and lets users select paused tasks', async () => {
  render(
    <MemoryRouter initialEntries={['/backup/tasks?view=failed']}>
      <BackupTasksPage />
    </MemoryRouter>,
  )
  await screen.findByText('订单归档')
  await act(() => setApplicationLanguage('en-US'))
  expect(screen.getByPlaceholderText('Task, node, storage or tag')).toBeInTheDocument()
  expect(screen.getByText('Last run failed')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Export filtered JSON' })).toBeEnabled()
  expect(screen.getByRole('link', { name: 'Runs' })).toHaveAttribute(
    'href',
    '/backup/records?taskId=7',
  )
  expect(screen.getByText('Outside window')).toBeInTheDocument()
  expect(listBackupTasks).toHaveBeenCalledTimes(1)
  expect(screen.queryByText('异地文件')).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: /Paused/ }))
  expect(await screen.findByText('异地文件')).toBeInTheDocument()
  expect(screen.queryByText('订单归档')).toBeNull()
})

it('reloads only task summaries after backup completion and cancels in-flight refreshes', async () => {
  const { unmount } = render(
    <MemoryRouter>
      <BackupTasksPage />
    </MemoryRouter>,
  )
  expect(await screen.findByText('订单归档')).toBeInTheDocument()
  vi.useFakeTimers()
  vi.mocked(listBackupTasks).mockImplementationOnce(() => new Promise(() => {}))
  await act(async () => {
    useEventStore
      .getState()
      .addEvent({ type: 'backup_failed', title: '', body: '', timestamp: 'now' })
    await vi.advanceTimersByTimeAsync(500)
  })
  expect(listBackupTasks).toHaveBeenCalledTimes(2)
  expect(listStorageTargets).toHaveBeenCalledTimes(1)
  unmount()
  expect(vi.mocked(listBackupTasks).mock.calls[1][0]?.aborted).toBe(true)
})

it('shows the actual last run and verification even without an RPO target', async () => {
  render(
    <MemoryRouter>
      <BackupTasksPage />
    </MemoryRouter>,
  )
  expect(await screen.findByText('订单归档')).toBeInTheDocument()
  expect(screen.getByText('失败')).toBeInTheDocument()
  expect(screen.getByRole('link', { name: /定时验证.*计划日历/ })).toHaveAttribute(
    'href',
    '/backup/calendar?taskId=7&view=verify',
  )
  expect(screen.getByRole('link', { name: /下次备份.*计划日历/ })).toHaveAttribute(
    'href',
    '/backup/calendar?taskId=7&view=backup',
  )
  expect(screen.getByRole('link', { name: 'Archive' })).toHaveAttribute(
    'href',
    '/storage-targets?storageTargetId=1',
  )
  expect(screen.getByRole('link', { name: '#9' })).toHaveAttribute(
    'href',
    '/storage-targets?storageTargetId=9',
  )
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
  const filters = screen.getByRole('button', { name: '筛选 (3)' })
  const controls = document.getElementById(filters.getAttribute('aria-controls')!)
  expect(filters).toHaveAttribute('aria-expanded', 'false')
  fireEvent.click(filters)
  expect(controls).toHaveAttribute('data-expanded', 'true')
  fireEvent.click(filters)
  expect(controls).toHaveAttribute('data-expanded', 'false')
  fireEvent.click(screen.getByRole('button', { name: '导出筛选 JSON' }))
  await waitFor(() => expect(exportBackupTasks).toHaveBeenCalledWith([7]))
  fireEvent.click(screen.getByRole('button', { name: '重置筛选' }))
  expect(screen.getByText('异地文件')).toBeInTheDocument()
  expect(screen.queryByText('立即执行')).toBeNull()
})

it('selects only the current page and never restores hidden selections after a refresh', async () => {
  useAuthStore.setState({ user: { id: 1, username: 'ops', displayName: 'Ops', role: 'operator' } })
  const [fixture] = await listBackupTasks()
  const tasks = Array.from({ length: 12 }, (_, index) => ({
    ...fixture,
    id: index + 1,
    name: '站点 ' + (index + 1),
  }))
  vi.mocked(listBackupTasks).mockResolvedValueOnce(tasks)
  render(
    <MemoryRouter>
      <BackupTasksPage />
    </MemoryRouter>,
  )
  await screen.findByText('站点 1')
  const firstPage = screen.getByRole('checkbox', { name: '选择本页' })
  fireEvent.click(firstPage)
  expect(screen.getByText('已选 10 个任务')).toBeVisible()
  expect(firstPage).toBeChecked()
  fireEvent.click(firstPage)
  expect(screen.queryByText('批量执行')).toBeNull()
  fireEvent.click(firstPage)
  fireEvent.click(screen.getByText('2'))
  await screen.findByText('站点 11')
  expect(screen.queryByText('批量执行')).toBeNull()
  fireEvent.click(screen.getByRole('checkbox', { name: '选择本页' }))
  expect(screen.getByText('已选 2 个任务')).toBeVisible()
  fireEvent.click(screen.getByRole('button', { name: '导出选中 JSON' }))
  expect(exportBackupTasks).toHaveBeenLastCalledWith([11, 12])
  vi.mocked(listBackupTasks).mockResolvedValueOnce([...tasks.slice(10), ...tasks.slice(0, 10)])
  fireEvent.click(screen.getByRole('button', { name: '刷新任务' }))
  await screen.findByText('站点 9')
  expect(screen.queryByText('批量执行')).toBeNull()
  vi.mocked(listBackupTasks).mockResolvedValueOnce(tasks)
  fireEvent.click(screen.getByRole('button', { name: '刷新任务' }))
  await screen.findByText('站点 11')
  expect(screen.queryByText('批量执行')).toBeNull()
  fireEvent.change(screen.getByPlaceholderText('任务、节点、存储或标签'), {
    target: { value: '站点' },
  })
  expect(screen.getByText('站点 1')).toBeVisible()
  expect(screen.queryByText('站点 11')).toBeNull()
})

it('drops batch selection when narrowing the list and prevents an empty export', async () => {
  useAuthStore.setState({ user: { id: 1, username: 'ops', displayName: 'Ops', role: 'operator' } })
  render(
    <MemoryRouter>
      <BackupTasksPage />
    </MemoryRouter>,
  )
  await screen.findByText('订单归档')
  fireEvent.click(screen.getByRole('checkbox', { name: '选择任务 订单归档' }))
  expect(screen.getByRole('checkbox', { name: '选择任务 异地文件' })).not.toBeChecked()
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

it('shows live triggers, GFS retention, legacy empty rules and related resources in task details', async () => {
  render(
    <MemoryRouter>
      <BackupTasksPage />
    </MemoryRouter>,
  )
  fireEvent.click(await screen.findByRole('button', { name: '订单归档' }))
  expect(await screen.findByText('维护窗口外，跳过')).toBeInTheDocument()
  expect(screen.getByText(/下次验证 ·/)).toBeInTheDocument()
  expect(screen.getByText('日 4 / 周 2')).toBeInTheDocument()
  expect(screen.getByText(/\/srv\/data/)).toBeInTheDocument()
  expect(
    within(screen.getByLabelText('存储目标')).getByRole('link', { name: 'Archive' }),
  ).toHaveAttribute('href', '/storage-targets?storageTargetId=1')
  expect(screen.getByRole('link', { name: 'Edge A' })).toHaveAttribute('href', '/nodes?nodeId=5')
  expect(screen.getByRole('link', { name: '计划日历' })).toHaveAttribute(
    'href',
    '/backup/calendar?taskId=7',
  )
  expect(screen.getByRole('link', { name: '查看备份记录' })).toHaveAttribute(
    'href',
    '/backup/records?taskId=7',
  )
  fireEvent.click(screen.getByRole('link', { name: '异地文件' }))
  await waitFor(() => expect(screen.queryByText('订单归档')).toBeNull())
})

it('links each accepted run and keeps only the rejected task selected for the next action', async () => {
  useAuthStore.setState({ user: { id: 1, username: 'ops', displayName: 'Ops', role: 'operator' } })
  vi.mocked(batchRunTasks).mockResolvedValueOnce([
    { id: 8, success: false, error: '节点离线' },
    { id: 7, success: true, recordId: 91 },
  ])
  render(
    <MemoryRouter>
      <BackupTasksPage />
    </MemoryRouter>,
  )
  await screen.findByText('订单归档')
  fireEvent.click(screen.getAllByRole('checkbox')[0])
  fireEvent.click(screen.getByText('批量执行'))
  expect(await screen.findByText('节点离线')).toBeInTheDocument()
  expect(screen.getByRole('link', { name: '查看记录 #91' })).toHaveAttribute(
    'href',
    '/backup/records?taskId=7&recordId=91',
  )
  fireEvent.click(screen.getByRole('button', { name: /未通过/ }))
  expect(screen.queryByText('查看记录 #91')).toBeNull()
  fireEvent.click(screen.getByText('完成'))
  expect(screen.getByText('已选 1 个任务')).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: '导出选中 JSON' }))
  await waitFor(() => expect(exportBackupTasks).toHaveBeenCalledWith([8]))
})

it('does not reselect or silently retry tasks after losing the response', async () => {
  useAuthStore.setState({ user: { id: 1, username: 'ops', displayName: 'Ops', role: 'operator' } })
  vi.mocked(batchToggleTasks).mockRejectedValueOnce(new Error('network offline'))
  render(
    <MemoryRouter>
      <BackupTasksPage />
    </MemoryRouter>,
  )
  await screen.findByText('订单归档')
  fireEvent.click(screen.getAllByRole('checkbox')[0])
  fireEvent.click(screen.getByText('批量停用'))
  expect(await screen.findByText(/请刷新任务列表并核对当前状态/)).toBeInTheDocument()
  expect(screen.queryByText('批量执行')).toBeNull()
  expect(batchToggleTasks).toHaveBeenCalledExactlyOnceWith([7, 8], false)
  expect(screen.getAllByRole('link', { name: '查看任务' })).toHaveLength(2)
})

it('filters from row labels with tag intersection and lets users undo without opening the filter panel', async () => {
  render(
    <MemoryRouter>
      <BackupTasksPage />
    </MemoryRouter>,
  )
  const tag = await screen.findByRole('button', { name: '筛选标签 finance' })
  fireEvent.click(tag)
  expect(screen.queryByText('异地文件')).toBeNull()
  expect(screen.getByRole('button', { name: '筛选标签 finance' })).toHaveAttribute(
    'aria-pressed',
    'true',
  )
  fireEvent.click(screen.getByRole('button', { name: '筛选标签 live' }))
  expect(screen.getByRole('button', { name: '筛选 (2)' })).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: '筛选标签 finance' }))
  expect(screen.getByText('异地文件')).toBeInTheDocument()
})

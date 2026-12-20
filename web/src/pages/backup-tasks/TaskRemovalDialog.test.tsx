import '../../i18n'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import { batchDeleteTasks, deleteBackupTask, previewTaskRemoval } from '../../services/backup-tasks'
import { TaskRemovalDialog } from './TaskRemovalDialog'

vi.mock('../../services/backup-tasks', () => ({
  batchDeleteTasks: vi.fn(),
  deleteBackupTask: vi.fn(),
  previewTaskRemoval: vi.fn(),
}))

const site = {
  id: 7,
  name: '站点',
  revision: 'rev-7',
  recordCount: 2,
  lockedCount: 0,
  totalSize: 1024,
  runningCount: 0,
}
const archive = { ...site, id: 9, name: '归档', revision: 'rev-9' }

afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

function open(ids = [7]) {
  const onClose = vi.fn()
  const onChanged = vi.fn()
  render(
    <MemoryRouter>
      <TaskRemovalDialog ids={ids} onClose={onClose} onChanged={onChanged} />
    </MemoryRouter>,
  )
  return { onClose, onChanged }
}

it('links to affected records and blocks removal until the scope is confirmed', async () => {
  vi.mocked(previewTaskRemoval).mockResolvedValue([site])
  vi.mocked(deleteBackupTask).mockResolvedValue({ deleted: true })
  const { onClose, onChanged } = open()
  expect(await screen.findByRole('link', { name: '查看备份记录' })).toHaveAttribute(
    'href',
    '/backup/records?taskId=7',
  )
  const remove = screen.getByRole('button', { name: '删除任务' })
  expect(remove).toBeDisabled()
  expect(screen.getByText(/1 个任务 · 2 条备份记录/)).toBeInTheDocument()
  fireEvent.click(screen.getByText('我确认删除以上任务及其备份数据'))
  fireEvent.click(remove)
  await waitFor(() => expect(onClose).toHaveBeenCalledOnce())
  expect(deleteBackupTask).toHaveBeenCalledExactlyOnceWith(7, 'rev-7')
  expect(onChanged).toHaveBeenCalledWith([7])
})

it('only allows a refresh for locked or active backups and unresolved dependents', async () => {
  vi.mocked(previewTaskRemoval)
    .mockResolvedValueOnce([{ ...site, lockedCount: 1, runningCount: 1, blockedBy: ['站点清理'] }])
    .mockResolvedValueOnce([site])
  open()
  expect(await screen.findByText('保留锁 1')).toBeInTheDocument()
  expect(screen.getByText(/站点清理/)).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: '删除任务' })).toBeNull()
  fireEvent.click(screen.getByText('重新预览'))
  expect(await screen.findByRole('button', { name: '删除任务' })).toBeDisabled()
  expect(deleteBackupTask).not.toHaveBeenCalled()
})

it('uses the server order, keeps individual errors and only rechecks failures', async () => {
  vi.mocked(previewTaskRemoval)
    .mockResolvedValueOnce([archive, site])
    .mockResolvedValueOnce([{ ...site, revision: 'now' }])
  vi.mocked(batchDeleteTasks).mockResolvedValue([
    { id: 9, success: true },
    { id: 7, success: false, error: '备份历史有更新' },
  ])
  const { onClose, onChanged } = open([7, 9])
  fireEvent.click(await screen.findByRole('checkbox'))
  fireEvent.click(screen.getByRole('button', { name: '删除任务' }))
  expect(await screen.findByText('备份历史有更新')).toBeInTheDocument()
  expect(batchDeleteTasks).toHaveBeenCalledExactlyOnceWith([9, 7], { 9: 'rev-9', 7: 'rev-7' })
  expect(onClose).not.toHaveBeenCalled()
  expect(onChanged).toHaveBeenCalledWith([9])
  fireEvent.click(screen.getByText('重新预览'))
  expect(await screen.findByRole('button', { name: '删除任务' })).toBeDisabled()
  expect(previewTaskRemoval).toHaveBeenLastCalledWith([7], expect.any(AbortSignal))
})

it('cancels the read-only check on close and never calls delete during preview', async () => {
  vi.mocked(previewTaskRemoval).mockImplementation(() => new Promise(() => {}))
  open()
  const signal = vi.mocked(previewTaskRemoval).mock.calls[0][1]
  cleanup()
  expect(signal.aborted).toBe(true)
  expect(deleteBackupTask).not.toHaveBeenCalled()
})

it('blocks deletion and opens the affected task scope when an archive path is shared', async () => {
  vi.mocked(previewTaskRemoval).mockResolvedValue([{ ...site, sharedCount: 2 }])
  open()
  expect(await screen.findByRole('link', { name: '查看路径冲突的 2 条备份' })).toHaveAttribute(
    'href',
    '/backup/records?taskId=7&conflicts=1',
  )
  expect(screen.queryByRole('button', { name: '删除任务' })).toBeNull()
  expect(screen.queryByRole('checkbox')).toBeNull()
  expect(deleteBackupTask).not.toHaveBeenCalled()
})

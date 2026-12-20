import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { previewStorageRemoval, deleteStorageTarget } from '../../services/storage-targets'
import { StorageRemovalDialog } from './StorageRemovalDialog'

vi.mock('../../services/storage-targets', () => ({
  previewStorageRemoval: vi.fn(),
  deleteStorageTarget: vi.fn(),
}))
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})
const free = {
  id: 3,
  name: 'Archive',
  updatedAt: '2026-12-18T00:00:00.123456789Z',
  canDelete: true,
  taskCount: 0,
  primaryCount: 0,
  additionalCount: 0,
  replicaCount: 0,
  runningCount: 0,
  detachedCount: 0,
}
function open() {
  const props = { id: 3, onClose: vi.fn(), onDeleted: vi.fn() }
  const view = render(
    <MemoryRouter>
      <StorageRemovalDialog {...props} />
    </MemoryRouter>,
  )
  return { ...props, ...view }
}
it('shows the correct record scopes for storage in use and never enables deletion', async () => {
  vi.mocked(previewStorageRemoval).mockResolvedValue({
    ...free,
    canDelete: false,
    taskCount: 3,
    primaryCount: 1,
    additionalCount: 2,
    replicaCount: 1,
    runningCount: 2,
  })
  open()
  expect(await screen.findByRole('link', { name: '其他直写记录' })).toHaveAttribute(
    'href',
    '/backup/records?additionalTargetId=3',
  )
  expect(screen.getByRole('link', { name: '主存储记录' })).toHaveAttribute(
    'href',
    '/backup/records?storageTargetId=3',
  )
  expect(screen.getByRole('link', { name: '仍有关联备份的副本' })).toHaveAttribute(
    'href',
    '/replication/records?destTargetId=3&status=success',
  )
  expect(screen.getByRole('link', { name: '关联任务' })).toHaveAttribute(
    'href',
    '/backup/tasks?storageTargetId=3',
  )
  expect(screen.getByRole('link', { name: '查看运行中的备份' })).toHaveAttribute(
    'href',
    '/backup/records?status=running',
  )
  expect(screen.getByRole('link', { name: '查看运行中的恢复' })).toHaveAttribute(
    'href',
    '/restore/records?status=running',
  )
  expect(screen.queryByText('删除配置')).toBeNull()
  expect(deleteStorageTarget).not.toHaveBeenCalled()
})
it('requires a new review after a conflict and only applies the reviewed revision', async () => {
  vi.mocked(previewStorageRemoval)
    .mockResolvedValueOnce(free)
    .mockResolvedValueOnce({ ...free, updatedAt: 'latest', detachedCount: 1 })
  vi.mocked(deleteStorageTarget)
    .mockRejectedValueOnce(new Error('conflict'))
    .mockResolvedValueOnce({ deleted: true })
  const { onDeleted } = open()
  fireEvent.click(await screen.findByRole('button', { name: '删除配置' }))
  await screen.findByText(/无法确认删除结果/)
  expect(deleteStorageTarget).toHaveBeenCalledWith(3, free.updatedAt)
  expect(screen.queryByText('删除配置')).toBeNull()
  expect(onDeleted).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', { name: '重新预览' }))
  const button = await screen.findByRole('button', { name: '删除配置' })
  expect(button).toBeDisabled()
  expect(screen.getByText('没有任务或备份依赖此配置。')).toBeVisible()
  expect(screen.queryByText('0')).toBeNull()
  fireEvent.click(screen.getByText(/已核对历史副本/))
  expect(button).toBeEnabled()
  await act(async () => {
    fireEvent.click(button)
    fireEvent.click(button)
  })
  await waitFor(() => expect(onDeleted).toHaveBeenCalledOnce())
  expect(deleteStorageTarget).toHaveBeenCalledTimes(2)
  expect(deleteStorageTarget).toHaveBeenLastCalledWith(3, 'latest')
})
it('does not allow removal if the server does not return the requested target', async () => {
  vi.mocked(previewStorageRemoval).mockResolvedValue({ ...free, id: 2 })
  const { unmount } = open()
  expect(await screen.findByText(/无法核对存储关联/)).toBeVisible()
  expect(screen.queryByText('删除配置')).toBeNull()
  unmount()
  expect(vi.mocked(previewStorageRemoval).mock.calls[0][1]?.aborted).toBe(true)
})

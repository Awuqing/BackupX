import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { deleteNode, previewNodeRemoval } from '../../services/nodes'
import { NodeRemovalDialog } from './NodeRemovalDialog'

vi.mock('../../services/nodes', () => ({ previewNodeRemoval: vi.fn(), deleteNode: vi.fn() }))
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

const free = {
  id: 7,
  name: 'Edge 07',
  isLocal: false,
  canDelete: true,
  taskCount: 0,
  backupCount: 0,
  runningCount: 0,
  restoreCount: 0,
  commandCount: 0,
}

function open() {
  const props = { id: 7, onClose: vi.fn(), onDeleted: vi.fn() }
  const view = render(
    <MemoryRouter>
      <NodeRemovalDialog {...props} />
    </MemoryRouter>,
  )
  return { ...props, ...view }
}

it('shows independent links to tasks, retained backups and active operations', async () => {
  vi.mocked(previewNodeRemoval).mockResolvedValue({
    ...free,
    canDelete: false,
    taskCount: 2,
    backupCount: 8,
    runningCount: 1,
    restoreCount: 1,
    commandCount: 3,
  })
  open()
  expect(await screen.findByRole('link', { name: '固定到此节点的任务' })).toHaveAttribute(
    'href',
    '/backup/tasks?nodeId=7',
  )
  expect(screen.getByRole('link', { name: '历史成功备份' })).toHaveAttribute(
    'href',
    '/backup/records?nodeId=7&status=success',
  )
  expect(screen.getByRole('link', { name: '运行中的备份' })).toHaveAttribute(
    'href',
    '/backup/records?nodeId=7&status=running',
  )
  expect(screen.getByRole('link', { name: '运行中的恢复' })).toHaveAttribute(
    'href',
    '/restore/records?nodeId=7&status=running',
  )
  expect(screen.getByText('排队或已下发的命令')).toBeVisible()
  expect(screen.getByText(/历史备份仍需通过原节点恢复/)).toBeVisible()
  expect(screen.queryByRole('button', { name: '删除节点' })).toBeNull()
  expect(deleteNode).not.toHaveBeenCalled()
})

it('discards a failed or stale review and submits only the confirmed node name once', async () => {
  vi.mocked(previewNodeRemoval)
    .mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValueOnce(free)
    .mockResolvedValueOnce({ ...free, name: 'East' })
  vi.mocked(deleteNode).mockRejectedValueOnce(new Error('renamed')).mockResolvedValueOnce(null)
  const { onDeleted } = open()
  expect(screen.getByRole('status')).toHaveTextContent('正在核对任务')
  expect(await screen.findByText(/无法核对节点关联/)).toBeVisible()
  fireEvent.click(screen.getByRole('button', { name: '重新预览' }))
  fireEvent.click(await screen.findByRole('button', { name: '删除节点' }))
  expect(await screen.findByText(/无法确认删除结果/)).toBeVisible()
  expect(deleteNode).toHaveBeenCalledWith(7, 'Edge 07')
  expect(onDeleted).not.toHaveBeenCalled()
  expect(screen.queryByRole('button', { name: '删除节点' })).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: '重新预览' }))
  expect(await screen.findByText('East')).toBeVisible()
  const button = screen.getByRole('button', { name: '删除节点' })
  await act(async () => {
    fireEvent.click(button)
    fireEvent.click(button)
  })
  await waitFor(() => expect(onDeleted).toHaveBeenCalledOnce())
  expect(deleteNode).toHaveBeenCalledTimes(2)
  expect(deleteNode).toHaveBeenLastCalledWith(7, 'East')
})

it.each([{ id: 6 }, { isLocal: true }, { name: ' ' }, { taskCount: 1 }, { commandCount: -1 }])(
  'refuses an inconsistent preview %o',
  async (override) => {
    vi.mocked(previewNodeRemoval).mockResolvedValue({ ...free, ...override })
    const { unmount } = open()
    expect(await screen.findByText(/无法核对节点关联/)).toBeVisible()
    expect(screen.queryByRole('button', { name: '删除节点' })).toBeNull()
    unmount()
    expect(vi.mocked(previewNodeRemoval).mock.calls[0][1]?.aborted).toBe(true)
  },
)

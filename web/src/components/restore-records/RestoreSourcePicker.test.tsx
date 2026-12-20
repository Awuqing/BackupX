import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { listRestoreSources } from '../../services/restore-records'
import type { BackupRecordDetail } from '../../types/backup-records'
import type { BackupTaskDetail } from '../../types/backup-tasks'
import { RestoreConfirmModal } from './RestoreConfirmModal'

vi.mock('../../services/restore-records', () => ({ listRestoreSources: vi.fn() }))
const source = {
  targetId: 8,
  type: 'local_disk',
  name: '异地副本',
  enabled: true,
  matched: 2,
  required: 2,
  selectable: true,
}
function windowFor(change: Partial<BackupRecordDetail> = {}) {
  const onConfirm = vi.fn()
  const record = {
    id: 3,
    taskId: 1,
    backupKind: 'differential',
    baseRecordId: 2,
    nodeId: 0,
    fileName: 'docs.tar',
    status: 'success',
    ...change,
  } as BackupRecordDetail
  const task = { id: 1, type: 'file', name: 'docs', sourcePaths: ['/srv/docs'] } as BackupTaskDetail
  const view = render(
    <RestoreConfirmModal
      visible
      loading={false}
      task={task}
      backupRecord={record}
      onCancel={vi.fn()}
      onConfirm={onConfirm}
    />,
  )
  return { onConfirm, view, start: screen.getByRole('button', { name: '开始恢复' }) }
}
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

it('loads on demand, allows a complete copy only and preserves the output directory', async () => {
  vi.mocked(listRestoreSources).mockResolvedValue([
    source,
    { ...source, targetId: 9, name: '已停用', enabled: false, selectable: false },
    { ...source, targetId: 10, name: '部分副本', matched: 1, selectable: false },
  ])
  const { start, onConfirm } = windowFor()
  expect(start).toBeEnabled()
  expect(listRestoreSources).not.toHaveBeenCalled()
  fireEvent.click(screen.getByText('指定其他目录'))
  fireEvent.change(screen.getByLabelText('恢复目录'), { target: { value: '/srv/new' } })
  fireEvent.click(screen.getByText('选择副本'))
  expect(start).toBeDisabled()
  expect(screen.getByText('待选择副本')).toBeInTheDocument()
  const copy = await screen.findByText('异地副本 · #8')
  expect(screen.getByRole('radio', { name: /已停用/ })).toBeDisabled()
  expect(screen.getByRole('radio', { name: /部分副本/ })).toBeDisabled()
  expect(screen.getByText('匹配 1 / 2 份 · 缺少归档')).toBeInTheDocument()
  fireEvent.click(copy)
  expect(screen.getByText('异地副本 · 副本 #8')).toBeInTheDocument()
  expect(start).toBeEnabled()
  fireEvent.click(start)
  expect(onConfirm).toHaveBeenCalledWith({ targetPath: '/srv/new', sourceTargetId: 8 })
  fireEvent.click(screen.getByText('刷新副本'))
  expect(screen.queryByText('异地副本 · 副本 #8')).toBeNull()
  expect(screen.getByText('待选择副本')).toBeInTheDocument()
  expect(start).toBeDisabled()
  await screen.findByText('异地副本 · #8')
  expect(start).toBeDisabled()
  fireEvent.click(screen.getByText('改用原存储'))
  expect(start).toBeEnabled()
  fireEvent.click(start)
  expect(onConfirm).toHaveBeenLastCalledWith({ targetPath: '/srv/new' })
})

it('keeps failures and empty results pending until explicitly returning to the original', async () => {
  vi.mocked(listRestoreSources)
    .mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValueOnce([])
  const { start } = windowFor()
  fireEvent.click(screen.getByText('选择副本'))
  await screen.findByText('无法读取副本记录。')
  expect(start).toBeDisabled()
  fireEvent.click(screen.getByText('刷新副本'))
  await screen.findByText(/没有具备可核验记录/)
  expect(start).toBeDisabled()
  fireEvent.click(screen.getByText('改用原存储'))
  expect(start).toBeEnabled()
})
it('aborts requests on close and never offers copies for remote or shared repositories', () => {
  vi.mocked(listRestoreSources).mockReturnValue(new Promise(() => {}))
  const { view } = windowFor()
  fireEvent.click(screen.getByText('选择副本'))
  const signal = vi.mocked(listRestoreSources).mock.calls[0][1]
  view.unmount()
  expect(signal.aborted).toBe(true)
  for (const change of [{ nodeId: 4, nodeLocal: false }, { backupKind: 'repository' as const }]) {
    const { view } = windowFor(change)
    expect(screen.queryByText('选择副本')).toBeNull()
    view.unmount()
  }
  expect(listRestoreSources).toHaveBeenCalledOnce()
})

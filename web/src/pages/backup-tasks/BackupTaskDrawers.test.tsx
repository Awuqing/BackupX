import '../../i18n'
import { Message } from '@arco-design/web-react'
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import { useAuthStore } from '../../stores/auth'
import type { BackupTaskDetail } from '../../types/backup-tasks'
import { getBackupTask, updateBackupTask } from '../../services/backup-tasks'
import { BackupTasksPage } from './BackupTasksPage'

const tasks = ['A', 'B'].map(
  (name, index) =>
    ({
      id: 7 + index,
      name,
      type: 'file',
      enabled: true,
      lastStatus: 'success',
      storageTargetIds: [1],
      sourcePaths: ['/srv/' + name],
      retentionDays: 1,
      maxBackups: 1,
      cronExpr: '',
      storageTargetName: 'Archive',
      maintenanceWindows: '',
    }) as BackupTaskDetail,
)

vi.mock('../../services/backup-tasks', () => ({
  getBackupTask: vi.fn(),
  updateBackupTask: vi.fn(async () => undefined),
  listBackupTasks: vi.fn(async () => tasks),
}))
vi.mock('../../services/nodes', () => ({ listNodes: async () => [] }))
vi.mock('../../services/storage-targets', () => ({
  testStorageTarget: vi.fn(),
  listStorageTargets: vi.fn(async () => [{ id: 1, name: 'Archive', enabled: true }]),
}))

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.clearAllMocks()
  useAuthStore.setState({ user: null })
})

function pendingTask(task: BackupTaskDetail) {
  let resolve!: (value: BackupTaskDetail) => void
  let reject!: (error: Error) => void
  const promise = new Promise<BackupTaskDetail>((ok, fail) => {
    resolve = ok
    reject = fail
  })
  return {
    promise,
    finish: () => act(async () => resolve(task)),
    fail: () => act(async () => reject(new Error(task.name))),
  }
}

async function setup() {
  const [first, second] = tasks.map(pendingTask)
  vi.mocked(getBackupTask)
    .mockReset()
    .mockReturnValueOnce(first.promise)
    .mockReturnValueOnce(second.promise)
  useAuthStore.setState({ user: { id: 1, username: 'ops', displayName: 'Ops', role: 'operator' } })
  const { unmount } = render(
    <MemoryRouter>
      <BackupTasksPage />
    </MemoryRouter>,
  )
  await screen.findByRole('button', { name: 'A' })
  return { first, second, unmount }
}

async function edit(name: string) {
  fireEvent.click(screen.getByRole('button', { name: name + ' 更多操作' }))
  const actions = await screen.findAllByText('编辑')
  fireEvent.click(actions[actions.length - 1])
}

it('keeps the latest task details after a slower request resolves', async () => {
  const { first, second } = await setup()
  fireEvent.click(screen.getByRole('button', { name: 'A' }))
  fireEvent.click(screen.getByRole('button', { name: 'B' }))
  await second.finish()
  expect(await screen.findByText('/srv/B')).toBeInTheDocument()
  await first.finish()
  expect(screen.getByText('/srv/B')).toBeInTheDocument()
  expect(screen.queryByText('/srv/A')).toBeNull()
})

it('saves the edited draft to the chosen task even when an older edit resolves late', async () => {
  const { first, second } = await setup()
  await edit('A')
  await edit('B')
  expect(vi.mocked(getBackupTask).mock.calls.map(([id]) => id)).toEqual([7, 8])
  await second.finish()
  const input = await screen.findByDisplayValue('B')
  fireEvent.change(input, { target: { value: 'Draft B' } })
  await first.finish()
  expect(screen.getByDisplayValue('Draft B')).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: '下一步' }))
  expect(screen.getByDisplayValue('/srv/B')).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: '下一步' }))
  fireEvent.click(screen.getByRole('button', { name: '保存任务' }))
  await waitFor(() =>
    expect(updateBackupTask).toHaveBeenCalledExactlyOnceWith(
      8,
      expect.objectContaining({ name: 'Draft B', sourcePaths: ['/srv/B'] }),
    ),
  )
})

it('keeps a new task draft after a pending edit resolves', async () => {
  const { first } = await setup()
  await edit('A')
  fireEvent.click(screen.getByRole('button', { name: '新建任务' }))
  const input = await screen.findByLabelText('任务名称')
  fireEvent.change(input, { target: { value: 'New draft' } })
  await first.finish()
  expect(screen.getByDisplayValue('New draft')).toBeInTheDocument()
})

it('does not reopen an editor after cancellation', async () => {
  const { first, second } = await setup()
  await edit('A')
  await edit('B')
  await second.finish()
  await screen.findByDisplayValue('B')
  fireEvent.click(screen.getByRole('button', { name: '取消' }))
  await waitFor(() => expect(screen.queryByDisplayValue('B')).toBeNull())
  await first.finish()
  expect(screen.queryByDisplayValue('A')).toBeNull()
})

it('only reports errors from the latest request when switching drawer types', async () => {
  const error = vi.spyOn(Message, 'error').mockReturnValue(vi.fn())
  const { first, second } = await setup()
  fireEvent.click(screen.getByRole('button', { name: 'A' }))
  await edit('B')
  await first.fail()
  expect(error).not.toHaveBeenCalled()
  await second.fail()
  expect(error).toHaveBeenCalledTimes(1)
})

it('aborts a pending edit and ignores failures on unmount', async () => {
  const error = vi.spyOn(Message, 'error').mockReturnValue(vi.fn())
  const { first, unmount } = await setup()
  await edit('A')
  unmount()
  expect(vi.mocked(getBackupTask).mock.calls[0][1]?.aborted).toBe(true)
  await first.fail()
  expect(error).not.toHaveBeenCalled()
})

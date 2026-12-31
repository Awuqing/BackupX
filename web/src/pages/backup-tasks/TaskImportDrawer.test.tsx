import '../../i18n'
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import { importBackupTasks, previewTaskImport } from '../../services/backup-tasks'
import { TaskImportDrawer } from './TaskImportDrawer'

vi.mock('../../services/backup-tasks', () => ({
  importBackupTasks: vi.fn(),
  previewTaskImport: vi.fn(),
}))

afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

const database = {
  name: '订单',
  type: 'mysql',
  enabled: true,
  cronExpr: '0 3 * * *',
  storageTargetNames: ['主存储'],
}
const site = { name: '站点', type: 'file', dependsOnTaskNames: ['订单'] }
const data = { version: 'v2', tasks: [database, site] }
const ready = [
  { position: 1, name: '订单', success: true, needsPassword: true },
  { position: 2, name: '站点', success: true },
]
function open() {
  const file = { name: 'tasks.json', size: 200, text: async () => JSON.stringify(data) } as File
  const changed = vi.fn()
  const view = render(
    <MemoryRouter>
      <TaskImportDrawer file={file} changed={changed} close={vi.fn()} />
    </MemoryRouter>,
  )
  return { ...view, changed }
}

it('previews without secrets, filters credentials, pauses by default and discards passwords after confirmation', async () => {
  vi.mocked(previewTaskImport).mockResolvedValueOnce(ready)
  vi.mocked(importBackupTasks).mockResolvedValueOnce([
    { position: 1, name: '订单', success: true, taskId: 9 },
    { position: 2, name: '站点', success: true, taskId: 10 },
  ])
  const { changed } = open()
  const confirm = await screen.findByRole('button', { name: '确认导入 2 个任务' })
  expect(previewTaskImport).toHaveBeenCalledWith(data, expect.any(AbortSignal))
  expect(importBackupTasks).not.toHaveBeenCalled()
  expect(screen.getByText(/MySQL · Master/)).toBeInTheDocument()
  expect(screen.getByText('将停用 · 0 3 * * *')).toBeInTheDocument()
  expect(confirm).toBeDisabled()
  expect(screen.getByText('上游任务 订单')).toBeInTheDocument()
  fireEvent.click(screen.getByText('还有 1 个任务需要填写密码'))
  expect(screen.queryByText('上游任务 订单')).not.toBeInTheDocument()
  const password = screen.getByLabelText('订单 的数据库密码')
  fireEvent.change(password, { target: { value: '********' } })
  expect(confirm).toBeDisabled()
  fireEvent.change(password, { target: { value: 'temporary' } })
  fireEvent.click(confirm)
  expect(await screen.findByText('导入结果')).toBeInTheDocument()
  expect(importBackupTasks).toHaveBeenCalledExactlyOnceWith({
    ...data,
    pauseOnImport: true,
    databasePasswords: { 订单: 'temporary' },
  })
  expect(changed).toHaveBeenCalledTimes(1)
  expect(screen.queryByDisplayValue('temporary')).not.toBeInTheDocument()
  expect(screen.getByText('站点 · #10')).toHaveAttribute('href', '/backup/tasks?taskId=10')
})

it('refuses incomplete previews and explicitly rechecks before importing a smaller selection', async () => {
  vi.mocked(previewTaskImport)
    .mockResolvedValueOnce([ready[0]])
    .mockResolvedValueOnce([
      ready[0],
      { position: 2, name: '站点', success: true, skipped: true, taskId: 5 },
    ])
  vi.mocked(importBackupTasks).mockResolvedValueOnce([
    { position: 1, name: '订单', success: false, error: '配置已变化' },
  ])
  open()
  expect(await screen.findByRole('alert')).toHaveTextContent('返回内容与所选文件不符')
  expect(screen.queryByText(/确认导入/)).not.toBeInTheDocument()
  fireEvent.click(screen.getByText('重新检查'))
  fireEvent.change(await screen.findByLabelText('订单 的数据库密码'), {
    target: { value: 'temporary' },
  })
  fireEvent.click(screen.getByText('沿用文件中的启用状态'))
  expect(screen.getByText('将启用 · 0 3 * * *')).toBeInTheDocument()
  fireEvent.click(screen.getByText('确认导入 1 个任务'))
  expect(await screen.findByText('配置已变化')).toBeInTheDocument()
  expect(screen.getByText('站点 · #5')).toBeInTheDocument()
  expect(importBackupTasks).toHaveBeenCalledExactlyOnceWith({
    ...data,
    tasks: [database],
    pauseOnImport: false,
    databasePasswords: { 订单: 'temporary' },
  })
  expect(screen.getByText('重新检查')).toBeInTheDocument()
})

it('cancels an in-flight preview on close', async () => {
  vi.mocked(previewTaskImport).mockImplementationOnce(() => new Promise(() => {}))
  const { unmount } = open()
  await waitFor(() => expect(previewTaskImport).toHaveBeenCalledOnce())
  const signal = vi.mocked(previewTaskImport).mock.calls[0][1]
  unmount()
  expect(signal.aborted).toBe(true)
  expect(importBackupTasks).not.toHaveBeenCalled()
})

it.each(['success', 'failure'])('keeps the new preview after a late import %s', async (outcome) => {
  vi.mocked(previewTaskImport).mockResolvedValue(ready)
  let finish!: () => void
  vi.mocked(importBackupTasks).mockImplementationOnce(
    () =>
      new Promise((resolve, reject) => {
        finish = () => {
          if (outcome === 'failure') reject(new Error('旧文件导入失败'))
          else resolve(ready)
        }
      }),
  )
  const { rerender, changed } = open()
  fireEvent.change(await screen.findByLabelText('订单 的数据库密码'), {
    target: { value: 'first' },
  })
  fireEvent.click(screen.getByText('确认导入 2 个任务'))
  expect(importBackupTasks).toHaveBeenCalledOnce()

  const next = { ...data, tasks: [{ ...database, cronExpr: '0 4 * * *' }, site] }
  const file = { name: 'tasks.json', size: 200, text: async () => JSON.stringify(next) } as File
  rerender(
    <MemoryRouter>
      <TaskImportDrawer file={file} changed={changed} close={vi.fn()} />
    </MemoryRouter>,
  )
  expect(await screen.findByText('将停用 · 0 4 * * *')).toBeInTheDocument()
  const password = screen.getByLabelText('订单 的数据库密码')
  expect(password).toHaveValue('')
  expect(password).toBeEnabled()
  fireEvent.change(password, { target: { value: 'second' } })
  await act(async () => finish())
  expect(changed).toHaveBeenCalledOnce()
  expect(screen.getByText('将停用 · 0 4 * * *')).toBeInTheDocument()
  expect(screen.getByLabelText('订单 的数据库密码')).toHaveValue('second')
  expect(screen.getByText('确认导入 2 个任务')).toBeEnabled()
})

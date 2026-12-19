import '../../i18n'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import { useAuthStore } from '../../stores/auth'
import { listStorageTargets } from '../../services/storage-targets'
import {
  listTaskTemplates,
  deleteTaskTemplate,
  getTaskTemplate,
} from '../../services/task-templates'
import { TaskTemplatesPage } from './TaskTemplatesPage'

vi.mock('../../services/task-templates', () => ({
  listTaskTemplates: vi.fn(),
  deleteTaskTemplate: vi.fn(),
  getTaskTemplate: vi.fn(),
}))
vi.mock('../../services/nodes', () => ({ listNodes: vi.fn(async () => []) }))
vi.mock('../../services/backup-tasks', () => ({ listBackupTasks: vi.fn(async () => []) }))
vi.mock('../../services/storage-targets', () => ({ listStorageTargets: vi.fn() }))
const item = {
  id: 1,
  name: '每日归档',
  taskType: 'file',
  description: '备份服务器',
  createdBy: 'admin',
  updatedAt: '2026-12-18T12:00:00Z',
  createdAt: '2026-12-12T12:00:00Z',
}
function open(role: string, query = '') {
  useAuthStore.setState({ user: { id: 1, username: 'ops', displayName: 'Ops', role } })
  vi.mocked(listTaskTemplates).mockResolvedValue([
    item,
    { ...item, id: 2, name: 'Orders', description: 'ledger', taskType: 'mysql' },
  ])
  render(
    <MemoryRouter useTransitions={false} initialEntries={['/task-templates?' + query]}>
      <TaskTemplatesPage />
    </MemoryRouter>,
  )
}
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
  useAuthStore.setState({ user: null })
})
it('scopes viewer links and exposes no mutation or credential form', async () => {
  open('viewer', 'templateId=2')
  expect(await screen.findByText('Orders')).toBeInTheDocument()
  expect(screen.queryByText('每日归档')).toBeNull()
  expect(screen.getByText('查看审计')).toHaveAttribute(
    'href',
    '/audit?targetType=task_template&targetId=2',
  )
  expect(screen.queryByRole('button', { name: /新建|应用|编辑|删除/ })).toBeNull()
  fireEvent.click(screen.getByText('重置筛选'))
  fireEvent.change(screen.getByPlaceholderText(/搜索名称/), { target: { value: '备份服务器' } })
  expect(await screen.findByText('每日归档')).toBeInTheDocument()
  expect(screen.queryByText('Orders')).toBeNull()
  expect(getTaskTemplate).not.toHaveBeenCalled()
  expect(listStorageTargets).not.toHaveBeenCalled()
})

it('directs an operator to configure storage before opening an unusable form', async () => {
  vi.mocked(listStorageTargets).mockResolvedValue([])
  open('operator')
  fireEvent.click(await screen.findByText('新建任务模板'))
  expect(await screen.findByText('存储目标')).toHaveAttribute('href', '/storage-targets')
  expect(screen.queryByLabelText('模板名称')).toBeNull()
})

it('requires explicit confirmation before deleting only the selected template', async () => {
  open('admin', 'type=file')
  fireEvent.click(await screen.findByText('删除'))
  expect(await screen.findByText(/已创建的任务和备份记录都会保留/)).toBeInTheDocument()
  expect(deleteTaskTemplate).not.toHaveBeenCalled()
  fireEvent.click(screen.getAllByText('删除')[1])
  await waitFor(() => expect(deleteTaskTemplate).toHaveBeenCalledWith(1))
})

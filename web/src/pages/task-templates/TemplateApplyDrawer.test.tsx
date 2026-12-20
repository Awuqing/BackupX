import '../../i18n'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import { applyTaskTemplate, type TaskTemplateDetail } from '../../services/task-templates'
import { TemplateApplyDrawer } from './TemplateApplyDrawer'

vi.mock('../../services/task-templates', () => ({ applyTaskTemplate: vi.fn() }))
const template = {
  id: 2,
  name: 'Sites',
  updatedAt: 'revision',
  payload: {
    type: 'file',
    storageTargetId: 1,
    sourcePaths: ['/template', '/files'],
    cronExpr: '',
    enabled: false,
  },
} as TaskTemplateDetail
function open(detail = template) {
  render(
    <MemoryRouter useTransitions={false}>
      <TemplateApplyDrawer detail={detail} nodes={[]} targets={[]} close={vi.fn()} />
    </MemoryRouter>,
  )
}
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

it('locates an invalid database override before sending any of the rows', async () => {
  open({
    ...template,
    maskedFields: ['dbPassword'],
    payload: { ...template.payload, type: 'mongodb', dbHost: 'db.invalid', dbName: 'app' },
  })
  fireEvent.click(await screen.findByRole('button', { name: '从表格粘贴' }))
  fireEvent.change(screen.getByLabelText('从表格粘贴'), { target: { value: 'A\nB\t\tone,two' } })
  fireEvent.click(screen.getByText('加入 2 行'))
  fireEvent.click(screen.getByText('创建 2 个任务'))
  expect(screen.getByText(/第 2 行.*仅支持一个库名/)).toBeVisible()
  expect(screen.getByLabelText('数据库名称')).toHaveValue('one,two')
  expect(applyTaskTemplate).not.toHaveBeenCalled()
})

it('collects passwords only for redirected rows and clears them after an attempt', async () => {
  vi.mocked(applyTaskTemplate).mockResolvedValueOnce([
    { name: 'A', success: false, error: '名称冲突' },
  ])
  open({
    ...template,
    maskedFields: ['dbPassword'],
    payload: {
      ...template.payload,
      type: 'mysql',
      dbHost: 'db.invalid',
      dbName: 'app',
      nodeId: 0,
    },
  })
  fireEvent.change(await screen.findByLabelText('任务名称'), { target: { value: 'A' } })
  expect(screen.queryByLabelText('数据库密码')).toBeNull()
  fireEvent.change(screen.getByLabelText('数据库主机'), { target: { value: 'other.invalid' } })
  fireEvent.click(screen.getByText('创建 1 个任务'))
  expect(applyTaskTemplate).not.toHaveBeenCalled()
  expect(screen.getByText('请为第 1 行填写数据库密码。')).toBeVisible()
  fireEvent.change(screen.getByLabelText('数据库密码'), { target: { value: 'per-row' } })
  fireEvent.click(screen.getByText('复制参数'))
  expect(screen.getByLabelText('数据库密码')).toHaveValue('')
  fireEvent.click(screen.getByText('移除'))
  fireEvent.click(screen.getByText('创建 1 个任务'))
  expect(await screen.findByText('名称冲突')).toBeVisible()
  expect(applyTaskTemplate).toHaveBeenCalledWith(
    2,
    [{ name: 'A', dbHost: 'other.invalid', dbPassword: 'per-row' }],
    'revision',
  )
  fireEvent.click(screen.getByText('修改 1 个失败项'))
  expect(screen.getByLabelText('数据库密码')).toHaveValue('')
})

it('keeps successes and retries only the corrected row with its path and original preview revision', async () => {
  vi.mocked(applyTaskTemplate)
    .mockResolvedValueOnce([
      { name: 'A', success: true, taskId: 12 },
      { name: 'B', success: false, error: '名称冲突' },
    ])
    .mockResolvedValueOnce([{ name: 'C', success: true, taskId: 15 }])
  open()
  fireEvent.click(await screen.findByRole('button', { name: '从表格粘贴' }))
  fireEvent.change(screen.getByLabelText('从表格粘贴'), { target: { value: 'A\nB\t/srv/b' } })
  fireEvent.click(screen.getByText('加入 2 行'))
  fireEvent.click(screen.getByText('创建 2 个任务'))
  expect(await screen.findByText('名称冲突')).toBeInTheDocument()
  expect(screen.getByText('A · #12')).toHaveAttribute('href', '/backup/tasks?taskId=12')
  expect(applyTaskTemplate).toHaveBeenNthCalledWith(
    1,
    2,
    [{ name: 'A' }, { name: 'B', sourcePaths: ['/srv/b'] }],
    'revision',
  )
  fireEvent.click(screen.getByText('修改 1 个失败项'))
  expect(screen.getByLabelText('任务名称')).toHaveValue('B')
  expect(screen.getByLabelText('源路径（每行一条）')).toHaveValue('/srv/b')
  fireEvent.change(screen.getByLabelText('任务名称'), { target: { value: ' C ' } })
  fireEvent.click(screen.getByText('创建 1 个任务'))
  expect(await screen.findByText('C · #15')).toBeInTheDocument()
  expect(screen.getByText('A · #12')).toBeInTheDocument()
  expect(applyTaskTemplate).toHaveBeenNthCalledWith(
    2,
    2,
    [{ name: 'C', sourcePaths: ['/srv/b'] }],
    'revision',
  )
})

it('prevents empty or duplicate tasks, keeping the form open when a request is rejected', async () => {
  open()
  fireEvent.click(await screen.findByText('创建 1 个任务'))
  expect(await screen.findByText(/第 1 行的任务名称须为/)).toBeInTheDocument()
  fireEvent.change(screen.getByLabelText('任务名称'), { target: { value: 'site' } })
  fireEvent.click(screen.getByText('复制参数'))
  fireEvent.change(screen.getByLabelText('任务名称'), { target: { value: 'site ' } })
  fireEvent.click(screen.getByText('创建 2 个任务'))
  expect(screen.getByText(/第 2 行的任务名称与前面重复/)).toBeInTheDocument()
  expect(applyTaskTemplate).not.toHaveBeenCalled()
  fireEvent.click(screen.getByText('移除'))
  vi.mocked(applyTaskTemplate).mockRejectedValueOnce(new Error('模板已变更'))
  fireEvent.click(screen.getByText('创建 1 个任务'))
  expect(await screen.findByText('模板已变更')).toHaveAttribute('role', 'alert')
  expect(screen.getByLabelText('任务名称')).toHaveValue('site')
})

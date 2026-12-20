import '../../i18n'
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { discoverDatabases } from '../../services/database'
import { DatabasePicker } from './DatabasePicker'

vi.mock('../../services/database', () => ({ discoverDatabases: vi.fn() }))
const find = vi.mocked(discoverDatabases)
afterEach(() => {
  cleanup()
  find.mockReset()
})
function connection() {
  return {
    dbHost: ' db.invalid ',
    dbPort: 3306,
    dbUser: ' app ',
    dbPassword: ' fixture ',
    dbType: 'mysql' as const,
    nodeId: 2,
    value: 'manual',
    onChange: vi.fn(),
  }
}
const submit = () => screen.getByRole('button', { name: '发现数据库' })

it.each([
  ['mysql', '-option'],
  ['postgresql', 'host=example.invalid'],
] as const)('excludes unsupported %s names from bulk selection', async (kind, invalid) => {
  const props = connection()
  find.mockResolvedValueOnce(['orders', invalid, 'data;logs', 'app,old'])
  render(<DatabasePicker {...props} dbType={kind} />)
  fireEvent.click(submit())
  expect(await screen.findByRole('checkbox', { name: invalid })).toBeDisabled()
  fireEvent.click(screen.getByRole('button', { name: '全选' }))
  expect(props.onChange).toHaveBeenCalledWith('manual,orders')
})

it('cancels a superseded query and ignores its late response', async () => {
  let finish!: (names: string[]) => void
  find
    .mockReturnValueOnce(
      new Promise((resolve) => {
        finish = resolve
      }),
    )
    .mockResolvedValueOnce(['new_db'])
  const props = connection()
  const view = render(<DatabasePicker {...props} />)
  fireEvent.click(submit())
  const [sent, signal] = find.mock.calls[0]
  expect(sent).toEqual({
    host: 'db.invalid',
    port: 3306,
    user: 'app',
    password: ' fixture ',
    type: 'mysql',
    nodeId: 2,
  })
  view.rerender(<DatabasePicker {...props} nodeId={5} />)
  expect(signal?.aborted).toBe(true)
  fireEvent.click(submit())
  expect(await screen.findByText('new_db')).toBeInTheDocument()
  await act(async () => finish(['old_db']))
  expect(screen.queryByText('old_db')).not.toBeInTheDocument()
  expect(screen.getByText('new_db')).toBeInTheDocument()
  view.rerender(<DatabasePicker {...props} nodeId={5} dbHost="changed.invalid" />)
  expect(screen.queryByText('new_db')).not.toBeInTheDocument()
  expect(props.onChange).not.toHaveBeenCalled()
})

it('never sends masked credentials, invalid ports or inactive requests', () => {
  const props = connection()
  const view = render(<DatabasePicker {...props} dbPassword=" ******** " />)
  expect(submit()).toBeDisabled()
  view.rerender(<DatabasePicker {...props} dbPort={65536} />)
  expect(submit()).toBeDisabled()
  expect(find).not.toHaveBeenCalled()
  find.mockReturnValueOnce(new Promise(() => {}))
  view.rerender(<DatabasePicker {...props} />)
  fireEvent.click(submit())
  view.unmount()
  expect(find.mock.calls[0][1]?.aborted).toBe(true)
})

it('drops the previous list on retry and keeps diagnostics private', async () => {
  find
    .mockResolvedValueOnce(['old'])
    .mockRejectedValueOnce(new Error('private-fixture'))
    .mockResolvedValueOnce([])
  render(<DatabasePicker {...connection()} />)
  fireEvent.click(submit())
  expect(await screen.findByText('old')).toBeInTheDocument()
  fireEvent.click(submit())
  expect(await screen.findByRole('alert')).not.toHaveTextContent('private-fixture')
  expect(screen.queryByText('old')).not.toBeInTheDocument()
  fireEvent.click(submit())
  expect(await screen.findByText('未发现用户数据库')).toBeInTheDocument()
  expect(screen.queryByRole('alert')).not.toBeInTheDocument()
})

it('scopes bulk selection to matching names and keeps manually entered databases', async () => {
  find.mockResolvedValueOnce(['app1', 'app2', 'logs', 'app2', 'app,logs'])
  const props = connection()
  const view = render(<DatabasePicker {...props} value="manual,logs" />)
  fireEvent.click(submit())
  const filter = await screen.findByLabelText('筛选库名')
  fireEvent.change(filter, { target: { value: 'APP' } })
  expect(screen.getByRole('checkbox', { name: 'app,logs' })).toBeDisabled()
  expect(screen.getByRole('status')).toHaveTextContent('匹配 3 个，共选 2 个')
  fireEvent.click(screen.getByRole('button', { name: '选择匹配项' }))
  expect(props.onChange).toHaveBeenLastCalledWith('manual,logs,app1,app2')
  view.rerender(<DatabasePicker {...props} value="manual,logs,app1,app2" />)
  fireEvent.click(screen.getByRole('button', { name: '取消匹配项' }))
  expect(props.onChange).toHaveBeenLastCalledWith('manual,logs')
  fireEvent.change(filter, { target: { value: 'missing' } })
  expect(screen.getByText('没有匹配的数据库')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: '选择匹配项' })).toBeDisabled()
})

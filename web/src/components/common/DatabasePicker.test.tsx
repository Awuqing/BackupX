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

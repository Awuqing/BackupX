import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { MemoryRouter, useLocation } from 'react-router-dom'
import '../../i18n'
import { globalSearch, type SearchResult } from '../../services/search'
import { GlobalSearch } from './GlobalSearch'

vi.mock('../../services/search', () => ({ globalSearch: vi.fn() }))
const search = vi.mocked(globalSearch)
const result: SearchResult = {
  query: '#8',
  tasks: [{ kind: 'task', title: '站点文件', id: 8, url: '/backup/tasks' }],
  records: [{ kind: 'record', title: '归档.tar', id: 8, url: '/backup/records' }],
  nodes: [],
  storage: [],
  totalCount: 2,
}

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.resetAllMocks()
})
function Location() {
  const { pathname, search } = useLocation()
  return <div data-testid="path">{pathname + search}</div>
}
function open() {
  vi.useFakeTimers()
  render(
    <MemoryRouter>
      <GlobalSearch />
      <Location />
    </MemoryRouter>,
  )
  fireEvent.keyDown(window, { ctrlKey: true, key: 'k' })
  return screen.getByRole('combobox', { name: '全局搜索' })
}
async function advance() {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(300)
  })
}
it('navigates shortcuts without a request and ignores IME confirmation', () => {
  const field = open()
  fireEvent.keyDown(field, { key: 'Enter', isComposing: true })
  expect(screen.getByTestId('path')).toHaveTextContent(/^\/$/)
  fireEvent.keyDown(field, { key: 'ArrowUp' })
  fireEvent.keyDown(field, { key: 'Enter' })
  expect(screen.getByTestId('path')).toHaveTextContent('/nodes?view=offline')
  expect(search).not.toHaveBeenCalled()
})
it('aborts obsolete requests and opens the selected record by ID', async () => {
  let finish!: (data: SearchResult) => void
  search
    .mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve
        }),
    )
    .mockResolvedValueOnce(result)
  const field = open()
  fireEvent.change(field, { target: { value: 'a' } })
  fireEvent.change(field, { target: { value: 'ab' } })
  await advance()
  expect(search).toHaveBeenCalledTimes(1)
  const first = search.mock.calls[0][1]
  fireEvent.change(field, { target: { value: ' #8 ' } })
  expect(first?.aborted).toBe(true)
  await advance()
  expect(search).toHaveBeenLastCalledWith('#8', expect.any(AbortSignal))
  await act(async () => {
    finish({ ...result, records: [] })
  })
  fireEvent.keyDown(field, { key: 'ArrowDown' })
  expect(screen.getByRole('option', { selected: true })).toHaveTextContent('归档.tar')
  fireEvent.keyDown(field, { key: 'Enter' })
  expect(screen.getByTestId('path')).toHaveTextContent('/backup/records?recordId=8')
  expect(search.mock.calls[1][1]?.aborted).toBe(true)
})
it('retries failures and keeps usable links when a service is unavailable', async () => {
  search
    .mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValueOnce({ ...result, unavailable: ['node'] })
  const field = open()
  fireEvent.change(field, { target: { value: '#8' } })
  await advance()
  expect(screen.getByText(/搜索失败/)).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: '重试' }))
  await advance()
  expect(screen.getByText(/部分数据不可用.*节点/)).toBeInTheDocument()
  fireEvent.click(screen.getByRole('option', { name: /站点文件/ }))
  expect(screen.getByTestId('path')).toHaveTextContent('/backup/tasks?taskId=8')
})

it('opens file recovery without including any archive names in the URL', () => {
  open()
  fireEvent.click(screen.getByText('文件恢复'))
  expect(screen.getByTestId('path')).toHaveTextContent('/restore/files')
  expect(search).not.toHaveBeenCalled()
})

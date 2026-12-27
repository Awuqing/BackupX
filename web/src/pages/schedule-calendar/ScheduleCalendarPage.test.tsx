import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import '../../i18n'
import { getScheduleCalendar } from '../../services/schedule-calendar'
import { task, start, week } from './test-fixtures'
import ScheduleCalendarPage from './ScheduleCalendarPage'

vi.mock('../../services/schedule-calendar', () => ({
  getScheduleCalendar: vi.fn(),
  previewCalendarRule: vi.fn(),
}))
const load = vi.mocked(getScheduleCalendar)
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})
function Location() {
  const location = useLocation()
  return <output data-testid="query">{location.search}</output>
}
function open(search = '') {
  render(
    <MemoryRouter initialEntries={['/backup/calendar' + search]}>
      <ScheduleCalendarPage />
      <Location />
    </MemoryRouter>,
  )
}
const busy = {
  ...week,
  tasks: [task, { ...task, id: 2, name: 'Archive' }],
  events: [
    start,
    { ...start, taskId: 2 },
    { ...start, kind: 'verify' as const, at: '2026-11-01T02:10:00-05:00' },
  ],
}

it('groups a busy instant once and lets filtered users inspect all eligible starts', async () => {
  load.mockResolvedValue(busy)
  open()
  const peers = await screen.findByRole('button', { name: '同秒 2 项' })
  expect(screen.getAllByText('11/01 · 01:30')).toHaveLength(1)
  expect(screen.getByText('Archive')).toHaveAttribute('href', '/backup/tasks?taskId=2')
  expect(screen.getAllByText('记录')[2]).toHaveAttribute('href', '/verify/records?taskId=1')
  fireEvent.click(screen.getByRole('button', { name: /01:00–02:00/ }))
  expect(screen.getByTestId('query')).toHaveTextContent('date=2026-11-01&hour=1')
  expect(screen.getAllByText('记录')).toHaveLength(2)
  expect(load).toHaveBeenCalledTimes(1)
  fireEvent.click(peers)
  expect(await screen.findAllByText('Archive')).toHaveLength(2)
})
it('keeps hidden tasks in simultaneous totals when selecting only one task', async () => {
  load.mockResolvedValue(busy)
  open('?taskId=1')
  const button = await screen.findByRole('button', { name: '同秒 2 项' })
  expect(screen.queryByText('Archive')).toBeNull()
  fireEvent.click(button)
  expect(await screen.findByText('Archive')).toBeVisible()
})
it('isolates a truncated task on request and allows returning to the full calendar', async () => {
  load
    .mockResolvedValueOnce({
      ...week,
      truncated: true,
      issues: [{ taskId: 1, kind: 'backup', code: 'limit' }],
    })
    .mockResolvedValue(week)
  open('?taskId=1')
  fireEvent.click(await screen.findByRole('button', { name: '仅加载此任务' }))
  fireEvent.click(await screen.findByRole('button', { name: '加载全部' }))
  await waitFor(() => expect(load).toHaveBeenCalledTimes(3))
  expect(load.mock.calls.map(([request]) => request.taskId)).toEqual([undefined, 1, undefined])
  expect(screen.getByTestId('query')).toHaveTextContent(/^\?taskId=1$/)
})
it('cancels a pending refresh when changing weeks and ignores its stale response', async () => {
  let finish!: (data: typeof week) => void
  load
    .mockResolvedValueOnce(week)
    .mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve
        }),
    )
    .mockResolvedValue({ ...week, tasks: [{ ...task, name: 'Later' }] })
  open()
  const next = await screen.findByRole('button', { name: '后七天' })
  fireEvent.click(screen.getByRole('button', { name: '刷新' }))
  await waitFor(() => expect(load).toHaveBeenCalledTimes(2))
  fireEvent.click(next)
  expect(await screen.findByText('Later')).toBeVisible()
  expect(load.mock.calls[1][1].aborted).toBe(true)
  await act(async () => finish(week))
  expect(screen.queryByText(task.name)).toBeNull()
  expect(load.mock.calls[2][0].offset).toBe(7)
})

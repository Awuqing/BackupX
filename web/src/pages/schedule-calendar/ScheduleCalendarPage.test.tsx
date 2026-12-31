import { Message } from '@arco-design/web-react'
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import i18n from '../../i18n'
import { saveBlob } from '../../services/download'
import { useAuthStore } from '../../stores/auth'
import {
  getScheduleCalendar,
  previewCalendarRule,
  updateCalendarRule,
} from '../../services/schedule-calendar'
import { task, start, week } from './test-fixtures'
import ScheduleCalendarPage from './ScheduleCalendarPage'

vi.mock('../../services/download', () => ({ saveBlob: vi.fn() }))
vi.mock('../../services/schedule-calendar', () => ({
  getScheduleCalendar: vi.fn(),
  previewCalendarRule: vi.fn(),
  updateCalendarRule: vi.fn(),
}))
const load = vi.mocked(getScheduleCalendar)
afterEach(() => {
  cleanup()
  useAuthStore.setState({ user: null })
  vi.restoreAllMocks()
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
it('shares rule actions while keeping skips and simultaneous starts on their own times', async () => {
  useAuthStore.setState({ user })
  load.mockResolvedValue({
    ...busy,
    events: [...busy.events, { ...start, at: '2026-11-02T01:30:00-05:00', outsideWindow: true }],
  })
  open('?taskId=1&view=backup')
  expect(await screen.findByText(task.name)).toBeVisible()
  expect(screen.getByRole('link', { name: '记录' })).toHaveAttribute(
    'href',
    '/backup/records?taskId=1',
  )
  expect(screen.getByRole('button', { name: '试排' })).toBeEnabled()
  const occurrences = screen.getAllByRole('listitem')
  expect(occurrences).toHaveLength(2)
  expect(occurrences[0]).toHaveTextContent('同秒 2 项')
  expect(occurrences[0]).not.toHaveTextContent('窗口外')
  expect(occurrences[1]).toHaveTextContent('窗口外，跳过')
  fireEvent.click(screen.getByRole('button', { name: '同秒 2 项' }))
  expect(await screen.findByText('Archive')).toBeVisible()
})

it('hides empty categories except the selected view and removes the unused mixed legend', async () => {
  load.mockResolvedValue(week)
  open('?view=outside')
  const outside = await screen.findByRole('button', { name: /^窗口外/ })
  expect(outside).toHaveAttribute('aria-pressed', 'true')
  expect(screen.queryByRole('button', { name: /^同秒触发/ })).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: /^全部/ }))
  expect(screen.queryByRole('button', { name: /^窗口外/ })).toBeNull()
  expect(screen.getByText(task.name)).toBeVisible()
  expect(screen.queryByText('混合')).toBeNull()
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
  const one = await screen.findByRole('button', { name: '仅加载此任务' })
  expect(screen.getByRole('button', { name: '导出日历' })).toBeDisabled()
  fireEvent.click(one)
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

it.each([
  ['zh-CN', '导出日历', /重复提醒.*移除.*旧.*事件/],
  ['en-US', 'Export calendar', /duplicate reminders.*remove.*previous import/i],
] as const)(
  'warns about repeated imports before downloading (%s)',
  async (lang, label, warning) => {
    const previous = i18n.language
    await i18n.changeLanguage(lang)
    try {
      load.mockResolvedValue(week)
      open()
      await screen.findByText(task.name)
      fireEvent.click(screen.getByRole('button', { name: label }))
      expect(await screen.findByText(warning)).toBeVisible()
      expect(saveBlob).not.toHaveBeenCalled()
    } finally {
      cleanup()
      await i18n.changeLanguage(previous)
    }
  },
)

it('confirms the complete time selection across pages and skips outside-window backups', async () => {
  load.mockResolvedValue({
    ...week,
    events: [
      ...Array.from({ length: 23 }, (_, i) => ({
        ...start,
        at: '2026-11-01T01:' + String(i).padStart(2, '0') + ':00-04:00',
        outsideWindow: i === 0,
      })),
      { ...start, at: '2026-11-02T18:35:00-05:00' },
    ],
  })
  open('?date=2026-11-01&hour=1&page=2')
  expect(await screen.findByText(task.name)).toBeVisible()
  expect(screen.getAllByText(/^01:2[0-2]$/, { selector: 'time' })).toHaveLength(3)
  fireEvent.click(screen.getByRole('button', { name: '导出日历' }))
  expect(await screen.findByText(/导出符合当前筛选的 22 项/)).toBeVisible()
  expect(saveBlob).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', { name: '下载 .ics' }))
  const [file, name] = vi.mocked(saveBlob).mock.calls[0]
  expect(file.type).toBe('text/calendar;charset=utf-8')
  expect(name).toBe('backupx-2026-11-01.ics')
})

const user = { id: 3, username: 'test', displayName: 'Operator', role: 'operator' }
const preview = vi.mocked(previewCalendarRule)
const update = vi.mocked(updateCalendarRule)
async function tryRule() {
  useAuthStore.setState({ user })
  load.mockResolvedValue(week)
  preview.mockResolvedValue({
    ...week,
    tasks: [{ ...task, cronExpr: '35 1 * * *' }],
    events: [{ ...start, at: '2026-11-01T01:35:00-04:00' }],
  })
  open()
  fireEvent.click(await screen.findByRole('button', { name: '试排' }))
  fireEvent.click(await screen.findByRole('button', { name: '+5 分钟' }))
  const edit = screen.getByRole('button', { name: '带入任务编辑' })
  await waitFor(() => expect(edit).toBeEnabled())
  expect(preview).toHaveBeenCalledWith(
    { taskId: 1, kind: 'backup', cronExpr: '35 1 * * *', days: 7, offset: 0 },
    expect.any(AbortSignal),
  )
  return edit
}
it('shows viewers only the read-only agenda and export actions', async () => {
  useAuthStore.setState({ user: { ...user, role: 'viewer' } })
  load.mockResolvedValue(week)
  open()
  expect(await screen.findByText(task.name)).toBeVisible()
  expect(screen.queryByRole('button', { name: '试排' })).toBeNull()
  expect(screen.getByRole('button', { name: '导出日历' })).toBeEnabled()
})
it('leaves the stored task alone when backing out of a trial', async () => {
  fireEvent.click(await tryRule())
  fireEvent.click(screen.getByRole('button', { name: '返回试排' }))
  fireEvent.click(screen.getByRole('button', { name: '取消' }))
  expect(update).not.toHaveBeenCalled()
  expect(screen.queryByText('返回试排')).toBeNull()
})
it('only writes on explicit confirmation and refreshes on success', async () => {
  const success = vi.spyOn(Message, 'success').mockReturnValue(vi.fn())
  const result = { taskId: 1, kind: 'backup' as const, cronExpr: '35 1 * * *' }
  let finish!: (value: typeof result) => void
  update.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve
      }),
  )
  fireEvent.click(await tryRule())
  const save = screen.getByRole('button', { name: '保存任务' })
  fireEvent.click(save, { detail: 2 })
  expect(update).not.toHaveBeenCalled()
  fireEvent.click(save)
  fireEvent.click(save)
  expect(update).toHaveBeenCalledTimes(1)
  expect(update).toHaveBeenCalledWith({ ...result, updatedAt: task.updatedAt })
  expect(success).not.toHaveBeenCalled()
  await act(async () => finish(result))
  expect(success).toHaveBeenCalledExactlyOnceWith('任务计划已更新')
  expect(load).toHaveBeenCalledTimes(2)
  expect(screen.queryByText('保存任务')).toBeNull()
})
it('requires a refresh if saving conflicts with a newer revision', async () => {
  update.mockRejectedValueOnce(new Error('任务已更改'))
  fireEvent.click(await tryRule())
  fireEvent.click(screen.getByRole('button', { name: '保存任务' }))
  expect(await screen.findByText('任务已更改')).toBeVisible()
  expect(screen.queryByRole('button', { name: '保存任务' })).toBeNull()
  expect(update).toHaveBeenCalledTimes(1)
})

import { http } from './http'
import { getScheduleCalendar, previewCalendarRule, updateCalendarRule } from './schedule-calendar'

afterEach(() => {
  vi.restoreAllMocks()
})
it('only sends dates and optional task ID on the cancellable calendar request', async () => {
  const get = vi.spyOn(http, 'get').mockResolvedValue({ data: { data: { dates: [] } } })
  const { signal } = new AbortController()
  const request = { offset: 7, days: 7, taskId: 12 }
  expect(await getScheduleCalendar(request, signal)).toEqual({ dates: [] })
  expect(get).toHaveBeenCalledWith('/backup/tasks/calendar', { params: request, signal })
})
it('keeps preview and explicit revision-checked saving separate', async () => {
  const post = vi.spyOn(http, 'post').mockResolvedValue({ data: { data: { events: [] } } })
  const put = vi.spyOn(http, 'put').mockResolvedValue({ data: { data: { taskId: 12 } } })
  const { signal } = new AbortController()
  const draft = { taskId: 12, kind: 'verify' as const, cronExpr: '25 2 * * *', offset: 14, days: 7 }
  await previewCalendarRule(draft, signal)
  expect(post).toHaveBeenCalledWith('/backup/tasks/calendar/preview', draft, { signal })
  expect(put).not.toHaveBeenCalled()
  const updatedAt = '2026-12-20T17:45:20.534675123+08:00'
  expect(await updateCalendarRule({ ...draft, updatedAt })).toEqual({ taskId: 12 })
  expect(put).toHaveBeenCalledWith('/backup/tasks/12/schedule', {
    kind: 'verify',
    cronExpr: draft.cronExpr,
    updatedAt,
  })
})

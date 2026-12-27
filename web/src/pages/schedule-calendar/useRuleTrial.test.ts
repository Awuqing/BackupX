import { act, cleanup, renderHook } from '@testing-library/react'
import '../../i18n'
import { previewCalendarRule } from '../../services/schedule-calendar'
import { calendarRows } from './calendar'
import { week, task } from './test-fixtures'
import { useRuleTrial } from './useRuleTrial'

vi.mock('../../services/schedule-calendar', () => ({ previewCalendarRule: vi.fn() }))
const preview = vi.mocked(previewCalendarRule)
const trial = { source: week, row: calendarRows(week)[0], offset: 0, single: false }
const first = '15 2 * * *'
const last = '25 2 * * *'
const response = (cronExpr: string) => ({ ...week, tasks: [{ ...task, cronExpr }] })
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
  vi.useRealTimers()
})
function mount() {
  vi.useFakeTimers()
  return renderHook(() => useRuleTrial(trial))
}
const tick = () =>
  act(async () => {
    await vi.advanceTimersByTimeAsync(320)
  })

it('drops stale requests, invalidates the previous result immediately, and never sends the unchanged rule', async () => {
  let finish!: (value: typeof week) => void
  preview
    .mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve
        }),
    )
    .mockResolvedValueOnce(response(last))
  const { result } = mount()
  await tick()
  expect(preview).not.toHaveBeenCalled()
  act(() => result.current.edit(first))
  await tick()
  act(() => result.current.edit(last))
  expect(preview.mock.calls[0][1].aborted).toBe(true)
  await tick()
  expect(result.current.outcome).toHaveProperty('comparison')
  await act(async () => finish(response(first)))
  expect(result.current.outcome).toHaveProperty('comparison')
  act(() => result.current.edit(' ' + last + ' '))
  expect(result.current.outcome).toHaveProperty('comparison')
  act(() => result.current.edit(task.cronExpr))
  expect(result.current.outcome).toBeUndefined()
  expect(result.current.pending).toBe(false)
  await tick()
  expect(preview).toHaveBeenCalledTimes(2)
})
it('debounces edits, permits retries and rejects a changed task', async () => {
  preview
    .mockRejectedValueOnce(Error('unavailable'))
    .mockResolvedValueOnce({ ...week, tasks: [{ ...task, cronExpr: last, updatedAt: 'new' }] })
  const { result } = mount()
  act(() => result.current.edit(first))
  act(() => result.current.edit(last))
  await tick()
  expect(preview).toHaveBeenCalledTimes(1)
  expect(result.current.outcome).toEqual({ error: 'unavailable' })
  act(() => result.current.recheck())
  await tick()
  expect(result.current.outcome).toEqual({ stale: true })
})

import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import '../../i18n'
import { calendarRows } from './calendar'
import { ScheduleGrid } from './ScheduleGrid'
import { start, week } from './test-fixtures'

afterEach(cleanup)

it('exposes day and hour totals, skips empty cells with the keyboard, and toggles selection', () => {
  const rows = calendarRows({
    ...week,
    events: [
      start,
      { ...start, kind: 'verify' },
      { ...start, at: '2026-11-01T08:00:00-05:00', outsideWindow: true },
    ],
  })
  const onSelect = vi.fn()
  const props = {
    dates: week.dates,
    generatedAt: week.generatedAt,
    timeZone: week.timeZone,
    rows,
    onSelect,
  }
  const { rerender } = render(<ScheduleGrid {...props} />)
  const day = screen.getByRole('button', { name: /查看 2026-11-01 的计划，共 3 次/ })
  fireEvent.click(day)
  expect(onSelect).toHaveBeenLastCalledWith({ date: week.dates[1], span: 1 })
  const first = screen.getByRole('button', { name: /01:00–02:00.*同秒触发 2/ })
  const second = screen.getByRole('button', { name: /08:00–09:00.*窗口外 1/ })
  expect(first.tabIndex).toBe(0)
  expect(second.tabIndex).toBe(-1)
  first.focus()
  fireEvent.keyDown(first, { key: 'ArrowRight' })
  expect(document.activeElement).toBe(second)
  fireEvent.click(second)
  const selection = { date: week.dates[1], span: 1 as const, hour: 8 }
  expect(onSelect).toHaveBeenLastCalledWith(selection)
  rerender(<ScheduleGrid {...props} selection={selection} />)
  expect(second.getAttribute('aria-pressed')).toBe('true')
  fireEvent.click(second)
  expect(onSelect).toHaveBeenLastCalledWith(undefined)
})

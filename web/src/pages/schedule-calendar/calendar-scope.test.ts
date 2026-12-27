import { calendarRows } from './calendar'
import { calendarScope } from './calendar-scope'
import { start, task, week } from './test-fixtures'

it('counts before filtering by view and time and retains peers from other tasks', () => {
  const data = {
    ...week,
    tasks: [task, { ...task, id: 2, nodeId: 2 }],
    events: [
      start,
      { ...start, taskId: 2 },
      { ...start, kind: 'verify' as const, at: '2026-11-01T04:00:00-05:00' },
    ],
  }
  const scope = calendarScope(
    data,
    calendarRows(data),
    new URLSearchParams('target=master&taskId=1&view=simultaneous&date=2026-11-01&hour=1'),
  )
  expect(scope.invalid).toBe(false)
  expect(scope.counts).toMatchObject({ all: 2, verify: 1, simultaneous: 1 })
  expect(scope.visible).toHaveLength(1)
  expect(scope.visible[0].simultaneous).toBe(2)
})
it.each([
  'date=2026-10-30',
  'taskId=not-a-task',
  'taskId=3200',
  'single=1',
  'target=node:17',
  'view=missing',
  'hour=8',
  'offset=5',
])('never broadens an unavailable scope %s', (value) => {
  const scope = calendarScope(week, calendarRows(week), new URLSearchParams(value))
  expect(scope.invalid).toBe(true)
  expect(scope.visible).toHaveLength(0)
})

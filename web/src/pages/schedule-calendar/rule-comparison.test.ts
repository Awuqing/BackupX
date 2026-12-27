import { calendarRows } from './calendar'
import { compareRule, shiftRule } from './rule-comparison'
import { start, task, week } from './test-fixtures'

const source = {
  ...week,
  tasks: [task, { ...task, id: 2, name: 'Other database' }],
  events: [
    { ...start, at: '2026-10-31T12:30:00-04:00' },
    start,
    { ...start, taskId: 2 },
    { ...start, kind: 'verify' as const, at: '2026-11-01T02:05:00-05:00' },
  ],
}
const expr = '5 2 * * *'
const preview = {
  ...week,
  generatedAt: '2026-11-01T00:05:00-04:00',
  tasks: [{ ...task, cronExpr: expr }],
  events: [
    { ...start, at: '2026-11-01T02:05:00-05:00' },
    source.events[3],
    { ...start, at: '2026-11-02T02:05:00-05:00', outsideWindow: true },
  ],
}
const selected = calendarRows(source)[1]

it('compares the remaining week and includes simultaneous checks on the same task', () => {
  const result = compareRule(source, preview, selected, expr)
  expect(result?.before).toMatchObject({ planned: 1, simultaneous: 1, sameNode: 1, outside: 0 })
  expect(result?.after).toMatchObject({ planned: 1, simultaneous: 1, sameNode: 1, outside: 1 })
  expect(result?.upcoming).toHaveLength(2)
  expect(source.tasks[0].cronExpr).toBe(task.cronExpr)
})
it('keeps the original task untouched, removing a collision without counting skipped entries', () => {
  const shifted = { ...preview, events: [{ ...start, at: '2026-11-01T02:07:00-05:00' }] }
  const result = compareRule(source, shifted, selected, expr)
  expect(result?.after).toMatchObject({ planned: 1, simultaneous: 0, sameNode: 0 })
  expect(result?.before.first?.at).toBe(start.at)
  expect(compareRule(source, { ...preview, truncated: true }, selected, expr)?.limited).toBe(true)
})
it('rejects a preview for another revision, rule, or rolled calendar', () => {
  expect(
    compareRule(
      source,
      { ...preview, tasks: [{ ...preview.tasks[0], updatedAt: 'changed' }] },
      selected,
      expr,
    ),
  ).toBeUndefined()
  expect(compareRule(source, preview, selected, '0 2 * * *')).toBeUndefined()
  expect(
    compareRule(source, { ...preview, dates: week.dates.slice(1) }, selected, expr),
  ).toBeUndefined()
})
it('moves simple minutes but never crosses a day or shifts advanced expressions', () => {
  expect(shiftRule('55 2 * * 1,3', 15)).toBe('10 3 * * 1,3')
  expect(shiftRule('0 */4 * * *', 5)).toBe('5 */4 * * *')
  expect(shiftRule('0 */4 * * *', -5)).toBeUndefined()
  expect(shiftRule('55 23 1 * *', 15)).toBeUndefined()
  expect(shiftRule('*/5 * * * *', 5)).toBeUndefined()
  expect(shiftRule('@every 2h', 5)).toBeUndefined()
})

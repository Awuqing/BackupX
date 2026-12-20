import { expect, it } from 'vitest'
import { buildSimpleSchedule, parseSimpleSchedule } from './simple-schedule'

it.each([
  '37 9 * * *',
  '0 0 * * 0,2,6',
  '59 23 31 * *',
  '*/30 * * * *',
  '* * * * *',
  '7 */6 * * *',
  '42 * * * *',
])('preserves the schedule of %s', (expr) => {
  const parsed = parseSimpleSchedule(expr)
  expect(parsed && buildSimpleSchedule(parsed)).toBe(expr)
})

it.each([
  '',
  '@every 30m',
  '0 8 * * 1-5',
  '0 8 1 * 1',
  '0 2 * 12 *',
  '0 0 8 * * *',
  '*/7 * * * *',
  '0 */5 * * *',
  '*/0 * * * *',
  '0 */0 * * *',
  '60 2 * * *',
  '59 24 * * *',
  '0 4 0 * *',
])('leaves %s to the scheduler', (expr) => {
  expect(parseSimpleSchedule(expr)).toBeUndefined()
})

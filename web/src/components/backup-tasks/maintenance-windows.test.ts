import { expect, it } from 'vitest'
import { formatWindows, parseWindows, windowError } from './maintenance-windows'

it('preserves selected calendar days across midnight, and all segments in order', () => {
  const windows = parseWindows(' time= 22:0 - 6:05 , days= Sunday |6|SUN ; ; time=1:2-2:3 ;')
  expect(windows).toEqual([
    { days: [6, 0], start: '22:00', end: '06:05' },
    { days: [1, 2, 3, 4, 5, 6, 0], start: '01:02', end: '02:03' },
  ])
  const formatted = formatWindows(windows ?? [])
  expect(formatted).toBe('days=sat|sun,time=22:00-06:05;time=01:02-02:03')
  expect(parseWindows(formatted)).toEqual(windows)
  expect(parseWindows(' ')).toEqual([])
  expect(formatWindows([])).toBe('')
})

it.each([
  '; ;',
  'days=mon',
  'time=1:5-01:05',
  'time=01:00-24:00',
  'time=06:00-23:60',
  'time=01:00-03:00,days=8',
  'time=01:00-03:00,days=mon|',
  'time=01:00-03:00,x=1',
  'time=01:00-03:00,days=5,days=sat',
  'time=01:00-03:00,time=02:00-03:00',
  'time=01:00-03:00;time=xx-yy',
  'time=01:00-03:00-04:00',
])('does not partially parse %s', (value) => {
  expect(parseWindows(value)).toBeUndefined()
})

it('reports incomplete visual edits instead of widening the window', () => {
  const slot = { days: [5], start: '22:00', end: '00:00' }
  expect(windowError(slot)).toBeUndefined()
  expect(windowError({ ...slot, days: [] })).toBe('windows.needDay')
  expect(windowError({ ...slot, start: '' })).toBe('windows.needTime')
  expect(windowError({ ...slot, start: '00:00' })).toBe('windows.sameTime')
})

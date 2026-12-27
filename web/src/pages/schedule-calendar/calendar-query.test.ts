import { calendarParams, calendarQuery, timeRange, timeSelection } from './calendar-query'

const dates = ['2026-12-31', '2027-01-01']
it('keeps midnight, clears stale hours on day changes and resets the page on filtering', () => {
  const params = new URLSearchParams('page=3&target=master&taskId=2&offset=21')
  const next = calendarParams(params, { date: dates[0], hour: 0, span: 4 })
  const selection = timeSelection(next, dates)
  expect(timeRange(selection!)).toBe('2026-12-31 · 00:00–04:00')
  expect(calendarQuery(next)).toMatchObject({ offset: 21, taskId: 2, page: 1, target: 'master' })
  const day = calendarParams(next, { date: dates[1] })
  expect(timeSelection(day, dates)).toEqual({ date: dates[1], span: 1 })
  expect(calendarParams(next, { offset: 0 }).toString()).toBe('target=master&taskId=2')
  expect(params.get('page')).toBe('3')
})

it('rejects out-of-range views, stale dates and unaligned periods in links', () => {
  const params = new URLSearchParams(
    'offset=28&view=x&taskId=1.2&single=1&date=2026-12-31&hour=23&span=4',
  )
  expect(calendarQuery(params)).toMatchObject({
    offset: 0,
    view: 'all',
    taskId: undefined,
    single: false,
  })
  expect(timeSelection(params, dates)).toEqual({ date: dates[0], span: 1 })
  expect(timeSelection(params, dates.slice(1))).toBeUndefined()
  expect(timeRange({ date: dates[1], hour: 20, span: 4 })).toBe('2027-01-01 · 20:00–24:00')
})

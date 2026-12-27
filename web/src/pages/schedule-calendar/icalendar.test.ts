import { calendarRows } from './calendar'
import { calendarFile } from './icalendar'
import { week, task, start } from './test-fixtures'

const labels = { backup: '备份', verify: '验证' }
it('exports eligible instants once in UTC even when their displayed hours repeat', () => {
  const rows = calendarRows({
    ...week,
    events: [
      start,
      { ...start, at: '2026-11-01T01:30:00-05:00' },
      { ...start, kind: 'verify' },
      { ...start, at: '2026-11-02T00:00:00Z', outsideWindow: true },
    ],
  })
  const file = calendarFile(rows, week.generatedAt, labels)
  expect(file).toContain('DTSTAMP:20261031T040000Z\r\n')
  expect(file).toContain('DTSTART:20261101T053000Z\r\n')
  expect(file).toContain('DTSTART:20261101T063000Z\r\n')
  expect(file).toContain('SUMMARY:验证 · Site assets\r\n')
  expect(file).not.toContain('20261102')
  const ids = file.replace(/\r\n /g, '').match(/^UID:.+/gm)
  expect(new Set(ids).size).toBe(3)
  expect(file.match(/BEGIN:VEVENT/g)).toHaveLength(3)
  expect(file).not.toMatch(/RRULE|DTEND|DURATION/)
  expect(file.endsWith('END:VCALENDAR\r\n')).toBe(true)
})
it('preserves UTF-8 and escapes punctuation and line breaks without exposing node details', () => {
  const name = '网站𠮷'.repeat(19) + '\\share,team;weekly\r\nBEGIN:VEVENT\nALARM:\t'
  const file = calendarFile(
    calendarRows({ ...week, tasks: [{ ...task, name, nodeName: 'internal-only' }] }),
    week.generatedAt,
    labels,
  )
  for (const line of file.split('\r\n'))
    expect(new TextEncoder().encode(line).length).toBeLessThanOrEqual(75)
  const unfolded = file.replace(/\r\n /g, '')
  expect(unfolded).toContain(
    'SUMMARY:备份 · ' +
      '网站𠮷'.repeat(19) +
      '\\\\share\\,team\\;weekly\\nBEGIN:VEVENT\\nALARM: \r\n',
  )
  expect(unfolded).not.toContain('internal-only')
  expect(unfolded.match(/^BEGIN:VEVENT/gm)).toHaveLength(1)
})

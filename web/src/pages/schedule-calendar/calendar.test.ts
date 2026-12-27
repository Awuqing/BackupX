import type { CalendarEvent, CalendarTask } from '../../types/schedule-calendar'
import { calendarCounts, calendarGrid, calendarRows, matchesView, utcOffset } from './calendar'

const task: CalendarTask = {
  id: 1,
  name: 'Site assets',
  type: 'file',
  enabled: true,
  nodeId: 0,
  verifyEnabled: true,
  verifyMode: 'deep',
  verifyCronExpr: '30 1 * * *',
  cronExpr: '30 1 * * *',
  tags: '',
  maintenanceWindows: '',
  updatedAt: '2026-10-28T01:25:00Z',
}
const start: CalendarEvent = {
  taskId: 1,
  at: '2026-11-01T01:30:00-04:00',
  kind: 'backup',
  outsideWindow: false,
}

it('uses Master calendar dates but distinguishes repeated hours and compares actual instants', () => {
  const rows = calendarRows({
    tasks: [task],
    events: [
      start,
      { ...start, kind: 'verify', at: '2026-11-01T01:30:00-05:00' },
      { ...start, at: '2026-11-02T00:15:00+09:00' },
    ],
  })
  expect(calendarGrid(['2026-11-01', '2026-11-02'], rows, 1).map((day) => day.total)).toEqual([
    2, 1,
  ])
  expect(calendarGrid(['2026-11-01'], rows, 4)[0].periods[0]).toEqual({
    all: 2,
    backup: 1,
    verify: 1,
    simultaneous: 0,
    outside: 0,
  })
  expect(utcOffset(rows[1].at)).toBe('UTC-05:00')
  expect(utcOffset(task.updatedAt)).toBe('UTC')
})

it('keeps skipped runs out of simultaneous starts and separates node pools from known nodes', () => {
  const tasks = [
    task,
    { ...task, id: 2, nodeId: 5, nodeLocal: true },
    { ...task, id: 3, nodePoolTag: 'edge' },
    { ...task, id: 4, nodeId: 7 },
  ]
  const events: CalendarEvent[] = [
    start,
    { ...start, taskId: 2 },
    { ...start, taskId: 3 },
    { ...start, taskId: 4, kind: 'verify' },
    { ...start, taskId: 4, outsideWindow: true },
    { ...start, at: '2026-11-01T01:30:01-04:00' },
  ]
  const rows = calendarRows({ tasks, events })
  expect(rows.map((row) => row.simultaneous)).toEqual([4, 4, 4, 4, 0, 1])
  expect(rows.map((row) => row.sameNode)).toEqual([3, 3, 0, 3, 0, 1])
  expect(rows.filter((row) => matchesView(row, 'outside'))).toEqual([rows[4]])
  expect(rows.filter((row) => matchesView(row, 'simultaneous'))).toHaveLength(4)
  expect(calendarCounts(rows)).toEqual({
    all: 6,
    backup: 5,
    verify: 1,
    simultaneous: 4,
    outside: 1,
  })
  // 过滤后仍可发现与其他任务的同秒触发。
  expect(calendarCounts(rows.filter((row) => row.taskId === 1)).simultaneous).toBe(1)
})

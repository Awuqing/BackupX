import type {
  CalendarEvent,
  CalendarTask,
  ScheduleCalendar,
  ScheduleKind,
} from '../../types/schedule-calendar'

export type CalendarRow = CalendarEvent & {
  task: CalendarTask
  date: string
  hour: number
  instant: number
  target: string
  simultaneous: number
  sameNode: number
}

export const views = ['all', 'backup', 'verify', 'simultaneous', 'outside'] as const
export type CalendarView = (typeof views)[number]

export function targetKey(task: CalendarTask, kind: ScheduleKind) {
  if (kind === 'verify') return 'master'
  if (task.nodePoolTag) return 'pool:' + task.nodePoolTag
  return task.nodeLocal || !task.nodeId ? 'master' : 'node:' + task.nodeId
}

export function utcOffset(at: string) {
  if (at.endsWith('Z')) return 'UTC'
  return 'UTC' + at.slice(-6)
}

// 日期与小时按响应中的 Master 当地时间归组。同秒比较则用真实时间戳，
// 夏令时回拨时两个相同的钟面时间可能相隔一小时。
export function calendarRows(data: Pick<ScheduleCalendar, 'tasks' | 'events'>) {
  const tasks = new Map(data.tasks.map((task) => [task.id, task]))
  const byInstant = new Map<number, number>()
  const byNode = new Map<string, number>()
  const rows: CalendarRow[] = []
  for (const event of data.events) {
    const task = tasks.get(event.taskId)
    if (!task) continue
    const instant = Date.parse(event.at)
    const target = targetKey(task, event.kind)
    const row: CalendarRow = {
      ...event,
      task,
      instant,
      target,
      date: event.at.slice(0, 10),
      hour: Number(event.at.slice(11, 13)),
      simultaneous: 0,
      sameNode: 0,
    }
    rows.push(row)
    if (event.outsideWindow) continue
    byInstant.set(instant, (byInstant.get(instant) ?? 0) + 1)
    // 节点池运行时才选定节点，不能把同一个池当成同一台机器。
    if (!target.startsWith('pool:')) {
      const key = instant + '/' + target
      byNode.set(key, (byNode.get(key) ?? 0) + 1)
    }
  }
  for (const row of rows) {
    if (row.outsideWindow) continue
    row.simultaneous = byInstant.get(row.instant) ?? 0
    row.sameNode = byNode.get(row.instant + '/' + row.target) ?? 0
  }
  return rows
}

export function matchesView(row: CalendarRow, view: CalendarView) {
  if (view === 'outside') return row.outsideWindow
  if (view === 'simultaneous') return row.simultaneous > 1
  return view === 'all' || row.kind === view
}

function emptyCounts() {
  return { all: 0, backup: 0, verify: 0, simultaneous: 0, outside: 0 }
}
export type CalendarCounts = ReturnType<typeof emptyCounts>

function add(counts: CalendarCounts, row: CalendarRow) {
  counts.all++
  counts[row.kind]++
  if (row.simultaneous > 1) counts.simultaneous++
  if (row.outsideWindow) counts.outside++
}

export function calendarCounts(rows: CalendarRow[]) {
  const counts = emptyCounts()
  for (const row of rows) add(counts, row)
  return counts
}

export function calendarGrid(dates: string[], rows: CalendarRow[], span: 1 | 2 | 4) {
  const days = dates.map((date) => ({
    date,
    total: 0,
    periods: Array.from({ length: 24 / span }, emptyCounts),
  }))
  const index = new Map(days.map((day) => [day.date, day]))
  for (const row of rows) {
    const day = index.get(row.date)
    if (!day) continue
    day.total++
    add(day.periods[Math.floor(row.hour / span)], row)
  }
  return days
}

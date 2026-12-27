import {
  buildSimpleSchedule,
  parseSimpleSchedule,
} from '../../components/CronInput/simple-schedule'
import type { ScheduleCalendar } from '../../types/schedule-calendar'
import { calendarRows, type CalendarRow } from './calendar'
import { rule } from './calendar-labels'

// 只移动可无损回填的简单计划。跨日或跨越间隔边界时由用户指定新规则。
export function shiftRule(expr: string, delta: number) {
  const parsed = parseSimpleSchedule(expr)
  if (!parsed) return
  if (parsed.mode === 'interval') {
    const minute = parsed.minute + delta
    if (parsed.unit === 'minutes' || minute < 0 || minute > 59) return
    return buildSimpleSchedule({ ...parsed, minute })
  }
  const minutes = parsed.hour * 60 + parsed.minute + delta
  if (minutes < 0 || minutes >= 24 * 60) return
  return buildSimpleSchedule({ ...parsed, hour: Math.floor(minutes / 60), minute: minutes % 60 })
}

function metrics(rows: CalendarRow[]) {
  const planned = rows.filter((row) => !row.outsideWindow)
  return {
    planned: planned.length,
    outside: rows.length - planned.length,
    simultaneous: planned.filter((row) => row.simultaneous > 1).length,
    sameNode: planned.filter((row) => row.sameNode > 1).length,
    first: planned[0],
  }
}

export function compareRule(
  source: ScheduleCalendar,
  preview: ScheduleCalendar,
  selected: CalendarRow,
  expr: string,
) {
  const { taskId, kind } = selected
  const candidate = preview.tasks[0]
  if (
    preview.tasks.length !== 1 ||
    candidate.id !== taskId ||
    candidate.updatedAt !== selected.task.updatedAt ||
    rule(candidate, kind) !== expr ||
    source.dates.join() !== preview.dates.join()
  )
    return
  // 试排期间已经过去的触发点应同时从两侧移除。替换整个任务，保留后端给出的另一条规则的相位。
  const cutoff = Date.parse(preview.generatedAt)
  const remaining = source.events.filter((event) => Date.parse(event.at) > cutoff)
  const peers = remaining.filter((event) => event.taskId !== taskId)
  const affected = (row: CalendarRow) => row.taskId === taskId && row.kind === kind
  const before = calendarRows({ tasks: source.tasks, events: remaining }).filter(affected)
  const after = calendarRows({
    tasks: [...source.tasks.filter((task) => task.id !== taskId), candidate],
    events: [...peers, ...preview.events],
  }).filter(affected)
  return {
    before: metrics(before),
    after: metrics(after),
    upcoming: after.slice(0, 5),
    issues: preview.issues.filter((issue) => issue.kind === kind),
    limited:
      source.issues.length > 0 ||
      preview.issues.length > 0 ||
      source.truncated ||
      preview.truncated,
  }
}
export type RuleComparison = NonNullable<ReturnType<typeof compareRule>>

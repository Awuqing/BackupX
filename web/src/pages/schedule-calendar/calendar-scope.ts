import type { ScheduleCalendar } from '../../types/schedule-calendar'
import { calendarCounts, matchesView, targetKey, type CalendarRow } from './calendar'
import { calendarQuery, inSelection, timeSelection } from './calendar-query'

// 只在完整预报上计算同秒数。筛选只改变显示项，不能让另一个节点的同时触发消失。
export function calendarScope(
  data: ScheduleCalendar,
  rows: CalendarRow[],
  params: URLSearchParams,
) {
  const query = calendarQuery(params)
  const { view, target, taskId, offset } = query
  const task = taskId ? data.tasks.find((task) => task.id === taskId) : undefined
  const selection = timeSelection(params, data.dates)
  const invalid =
    (params.has('taskId') && !task) ||
    (params.has('single') && !query.single) ||
    (params.has('view') && params.get('view') !== view) ||
    (params.has('offset') && params.get('offset') !== String(offset)) ||
    (params.has('date') && !selection) ||
    (params.has('hour') && selection?.hour == null) ||
    (params.has('span') && String(selection?.span) !== params.get('span')) ||
    (!!target &&
      !data.tasks.some(
        (item) =>
          targetKey(item, 'backup') === target || (item.verifyEnabled && target === 'master'),
      ))
  const scoped = invalid
    ? []
    : rows.filter((row) => (!taskId || row.taskId === taskId) && (!target || row.target === target))
  const counts = calendarCounts(scoped)
  const matching = scoped.filter((row) => matchesView(row, view))
  const visible = selection ? matching.filter((row) => inSelection(row, selection)) : matching
  const filtered = !!(invalid || target || taskId || view !== 'all' || selection)
  const empty =
    task && !task.enabled
      ? 'disabled'
      : task && !task.cronExpr && !task.verifyEnabled
        ? 'manual'
        : !data.tasks.length
          ? 'noTasks'
          : filtered
            ? 'noMatches'
            : 'noTriggers'
  return { query, task, invalid, selection, filtered, counts, matching, visible, empty }
}

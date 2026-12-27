import { positiveId } from '../backup-records/record-filters'
import { views, type CalendarRow } from './calendar'

export interface TimeSelection {
  date: string
  hour?: number
  span: 1 | 2 | 4
}

export function calendarQuery(params: URLSearchParams) {
  const offset = Number(params.get('offset'))
  const taskId = positiveId(params.get('taskId'))
  return {
    offset: [7, 14, 21].includes(offset) ? offset : 0,
    taskId,
    single: Boolean(taskId && params.get('single') === '1'),
    view: views.find((view) => view === params.get('view')) ?? 'all',
    page: positiveId(params.get('page')) ?? 1,
    target: params.get('target') ?? '',
  }
}

// 选择使用服务端返回的具体日期，隔日刷新后不能把昨天的详情错放到今天。
export function timeSelection(params: URLSearchParams, dates: string[]): TimeSelection | undefined {
  const date = params.get('date')
  if (!date || !dates.includes(date)) return
  const span = params.get('span')
  const size = span === '4' ? 4 : span === '2' ? 2 : 1
  const raw = params.get('hour')
  const hour = raw !== null && /^\d{1,2}$/.test(raw) ? Number(raw) : NaN
  if (hour < 24 && hour % size === 0) return { date, hour, span: size }
  return { date, span: 1 }
}

export function inSelection(row: CalendarRow, selection?: TimeSelection) {
  if (!selection) return true
  const { date, hour, span } = selection
  return row.date === date && (hour == null || (row.hour >= hour && row.hour < hour + span))
}

export type CalendarChange = (values: Record<string, string | number | undefined>) => void

export function calendarParams(params: URLSearchParams, values: Parameters<CalendarChange>[0]) {
  const next = new URLSearchParams(params)
  if (!('page' in values)) next.delete('page')
  if ('offset' in values) next.delete('date')
  if ('date' in values || 'offset' in values) {
    next.delete('hour')
    next.delete('span')
  }
  for (const [key, value] of Object.entries(values)) {
    if (
      value == null ||
      value === '' ||
      (value === 1 && (key === 'page' || key === 'span')) ||
      (key === 'offset' && value === 0) ||
      (key === 'view' && value === 'all')
    )
      next.delete(key)
    else next.set(key, String(value))
  }
  return next
}

export const timeLabel = (hour: number) => String(hour).padStart(2, '0') + ':00'

export function timeRange(selection: TimeSelection) {
  const { date, hour, span } = selection
  return hour == null ? date : date + ' · ' + timeLabel(hour) + '–' + timeLabel(hour + span)
}

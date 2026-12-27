import type { CalendarPreview, CalendarQuery, ScheduleCalendar } from '../types/schedule-calendar'
import { http, type ApiEnvelope, unwrapApiEnvelope } from './http'

export async function getScheduleCalendar(query: CalendarQuery, signal: AbortSignal) {
  const response = await http.get<ApiEnvelope<ScheduleCalendar>>('/backup/tasks/calendar', {
    params: query,
    signal,
  })
  return unwrapApiEnvelope(response.data)
}

// 试排只提交一条待比较的规则，不读取完整任务配置，也不保存变更。
export async function previewCalendarRule(draft: CalendarPreview, signal: AbortSignal) {
  const response = await http.post<ApiEnvelope<ScheduleCalendar>>(
    '/backup/tasks/calendar/preview',
    draft,
    { signal },
  )
  return unwrapApiEnvelope(response.data)
}

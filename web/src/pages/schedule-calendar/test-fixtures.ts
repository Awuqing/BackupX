import type { CalendarEvent, CalendarTask, ScheduleCalendar } from '../../types/schedule-calendar'

export const task: CalendarTask = {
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
export const start: CalendarEvent = {
  taskId: 1,
  at: '2026-11-01T01:30:00-04:00',
  kind: 'backup',
  outsideWindow: false,
}

export const week: ScheduleCalendar = {
  generatedAt: '2026-10-31T00:00:00-04:00',
  timeZone: 'America/New_York',
  dates: [
    '2026-10-31',
    '2026-11-01',
    '2026-11-02',
    '2026-11-03',
    '2026-11-04',
    '2026-11-05',
    '2026-11-06',
  ],
  tasks: [task],
  events: [start],
  issues: [],
  truncated: false,
}

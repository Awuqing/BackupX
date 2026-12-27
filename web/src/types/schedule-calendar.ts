import type { BackupTaskSummary } from './backup-tasks'

export type CalendarTask = Pick<
  BackupTaskSummary,
  | 'id'
  | 'name'
  | 'type'
  | 'enabled'
  | 'cronExpr'
  | 'verifyEnabled'
  | 'verifyCronExpr'
  | 'verifyMode'
  | 'maintenanceWindows'
  | 'nodeId'
  | 'nodeName'
  | 'nodePoolTag'
  | 'tags'
  | 'updatedAt'
> & { nodeLocal?: boolean }

export type ScheduleKind = 'backup' | 'verify'

export interface CalendarEvent {
  taskId: number
  kind: ScheduleKind
  at: string
  outsideWindow: boolean
}

export interface CalendarIssue {
  taskId: number
  kind: ScheduleKind
  code: 'invalidSchedule' | 'invalidWindow' | 'missingAnchor' | 'limit'
}

export interface ScheduleCalendar {
  generatedAt: string
  timeZone: string
  dates: string[]
  tasks: CalendarTask[]
  events: CalendarEvent[]
  issues: CalendarIssue[]
  truncated: boolean
}

export interface CalendarQuery {
  offset: number
  days: number
  taskId?: number
}

export interface CalendarPreview extends CalendarQuery {
  taskId: number
  kind: ScheduleKind
  cronExpr: string
}

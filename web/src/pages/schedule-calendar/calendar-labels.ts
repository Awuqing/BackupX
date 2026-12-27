import type { TFunction } from 'i18next'
import type { CalendarTask, ScheduleKind } from '../../types/schedule-calendar'
import { targetKey } from './calendar'

export function targetLabel(task: CalendarTask, kind: ScheduleKind, t: TFunction) {
  if (targetKey(task, kind) === 'master') return 'Master'
  return task.nodePoolTag
    ? t('calendar.pool', { tag: task.nodePoolTag })
    : task.nodeName || '#' + task.nodeId
}

export function rule(task: CalendarTask, kind: ScheduleKind) {
  return kind === 'backup' ? task.cronExpr : task.verifyCronExpr
}

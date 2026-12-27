import type { BackupTaskSummary } from '../../types/backup-tasks'
import type { BackupTimelinePoint } from '../../types/dashboard'

export function summarizeTimeline(points: BackupTimelinePoint[]) {
  let success = 0
  let failed = 0
  let running = 0
  let peak = 0
  for (const point of points) {
    success += point.success
    failed += point.failed
    running += point.total - point.success - point.failed
    peak = Math.max(peak, point.total)
  }
  const completed = success + failed
  return {
    success,
    failed,
    running,
    completed,
    // 用整数刻度显示低频任务，避免只有一次备份时出现小数刻度。
    step: Math.max(1, Math.ceil(peak / 4)),
    rate: completed === 0 ? null : success / completed,
  }
}

export function recordRange(first: string, last = first) {
  return '/backup/records?' + new URLSearchParams({ from: first, to: last }).toString()
}

interface Trigger {
  taskId: number
  name: string
  kind: 'backup' | 'verify'
  time: number
  outsideWindow: boolean
}

// 仅展示调度器已注册的下次触发时间，不从 cron 字符串推算实际执行时间。
export function nextTriggers(tasks: BackupTaskSummary[], now: number) {
  const triggers: Trigger[] = []
  for (const task of tasks) {
    if (!task.enabled) continue
    const add = (kind: Trigger['kind'], at?: string) => {
      if (!at) return
      const time = Date.parse(at)
      if (!Number.isFinite(time) || time < now) return
      triggers.push({
        taskId: task.id,
        name: task.name,
        kind,
        time,
        outsideWindow: kind === 'backup' && !!task.nextBackupOutsideWindow,
      })
    }
    add('backup', task.nextBackupAt)
    if (task.verifyEnabled) add('verify', task.nextVerifyAt)
  }
  return triggers.sort((a, b) => a.time - b.time || a.taskId - b.taskId)
}

// 窗口外的计划会跳过，单独提示，不能把它当成下一次备份。
export function triggerPreview(triggers: Trigger[]) {
  return [
    triggers.find((trigger) => trigger.kind === 'backup' && !trigger.outsideWindow),
    triggers.find((trigger) => trigger.kind === 'verify'),
    triggers.find((trigger) => trigger.outsideWindow),
  ].filter((trigger) => trigger !== undefined)
}

import type { BackupTaskSummary } from '../../types/backup-tasks'
import { canScheduleVerification } from '../../utils/verification'

export const taskViews = [
  { value: '', label: 'taskList.all' },
  { value: 'running', label: 'records.statusRunning' },
  { value: 'failed', label: 'taskList.recentFailure' },
  { value: 'enabled', label: 'common.enabled' },
  { value: 'disabled', label: 'taskList.paused' },
]

export const protectionFilters = [
  { value: 'noVerification', label: 'taskList.noCheck' },
  { value: 'noRpo', label: 'reports.noRpo' },
  { value: 'outsideWindow', label: 'taskList.outsideNext' },
]

export function taskTags(task: BackupTaskSummary) {
  return (task.tags || '')
    .split(',')
    .map((value) => value.trim())
    .filter(Boolean)
}

export function matchesTaskView(task: BackupTaskSummary, view: string) {
  switch (view) {
    case 'enabled':
      return task.enabled
    case 'disabled':
      return !task.enabled
    case 'running':
    case 'failed':
      return task.lastStatus === view
    default:
      return true
  }
}

// 保护缺口只统计已启用的任务，仪表盘和任务列表使用同一口径。
export function matchesProtection(task: BackupTaskSummary, filter: string) {
  switch (filter) {
    case 'noVerification':
      return (
        task.enabled &&
        canScheduleVerification(task) &&
        !(task.verifyEnabled && task.verifyCronExpr?.trim())
      )
    case 'noRpo':
      return task.enabled && !task.slaHoursRpo
    case 'outsideWindow':
      return task.enabled && !!task.nextBackupOutsideWindow
    default:
      return true
  }
}

export function filterTaskScope(
  tasks: BackupTaskSummary[],
  params: URLSearchParams,
  localNodeId = 0,
) {
  const query = params.get('q')?.trim().toLowerCase()
  const tags = params.getAll('tag')
  const type = params.get('type')
  const taskId = params.get('taskId')
  const targetId = params.get('storageTargetId')
  const nodeId = params.get('nodeId')
  const pool = params.get('nodePool')
  const protection = params.get('protection') || ''

  return tasks.filter((task) => {
    if (taskId && String(task.id) !== taskId) return false
    if (type && task.type !== type) return false
    if (pool && task.nodePoolTag !== pool) return false
    // 节点清单不可用时，概览用原始 ID 0 链接未显式绑定的本机任务。
    const assigned = nodeId === '0' ? task.nodeId : task.nodeId || localNodeId
    if (nodeId && (task.nodePoolTag || String(assigned) !== nodeId)) return false
    if (
      targetId &&
      String(task.storageTargetId) !== targetId &&
      !task.storageTargetIds?.includes(Number(targetId)) &&
      !task.replicationTargetIds?.includes(Number(targetId))
    )
      return false
    if (!matchesProtection(task, protection)) return false
    const assignedTags = taskTags(task)
    if (!tags.every((tag) => assignedTags.includes(tag))) return false
    if (!query) return true
    return [
      task.name,
      task.nodeName,
      task.nodePoolTag,
      task.tags,
      task.storageTargetName,
      ...(task.storageTargetNames ?? []),
    ].some((value) => value?.toLowerCase().includes(query))
  })
}

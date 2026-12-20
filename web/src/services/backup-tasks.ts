import { http, type ApiEnvelope, unwrapApiEnvelope } from './http'
import { downloadExport } from './download'
import type {
  BackupTaskDetail,
  BackupTaskPayload,
  BackupTaskSummary,
  BackupTaskTogglePayload,
} from '../types/backup-tasks'
import type { BackupRecordDetail } from '../types/backup-records'

export interface ScheduledTrigger {
  at: string
  outsideWindow: boolean
}

export type RetentionPolicy = Pick<
  BackupTaskPayload,
  'retentionDays' | 'maxBackups' | 'keepDaily' | 'keepWeekly' | 'keepMonthly' | 'keepYearly'
>

export interface RetentionPreview {
  total: number
  candidates: number
  candidateSize: number
  locked: number
  protectedBases: number
  protectedShared?: number
  oldestIds: number[]
}

export async function previewRetention(id: number, policy: RetentionPolicy, signal: AbortSignal) {
  const response = await http.post<ApiEnvelope<RetentionPreview>>(
    `/backup/tasks/${id}/retention-preview`,
    policy,
    { signal },
  )
  return unwrapApiEnvelope(response.data)
}

export async function previewSchedule(
  cronExpr: string,
  maintenanceWindows: string,
  signal: AbortSignal,
) {
  const response = await http.post<ApiEnvelope<ScheduledTrigger[]>>(
    '/backup/tasks/schedule-preview',
    { cronExpr, maintenanceWindows },
    { signal },
  )
  return unwrapApiEnvelope(response.data)
}

export async function listBackupTasks(signal?: AbortSignal) {
  const response = await http.get<ApiEnvelope<BackupTaskSummary[]>>('/backup/tasks', { signal })
  return unwrapApiEnvelope(response.data)
}

export async function getBackupTask(id: number, signal?: AbortSignal) {
  const response = await http.get<ApiEnvelope<BackupTaskDetail>>(`/backup/tasks/${id}`, { signal })
  return unwrapApiEnvelope(response.data)
}

export async function createBackupTask(payload: BackupTaskPayload) {
  const response = await http.post<ApiEnvelope<BackupTaskDetail>>('/backup/tasks', payload)
  return unwrapApiEnvelope(response.data)
}

export async function updateBackupTask(id: number, payload: BackupTaskPayload) {
  const response = await http.put<ApiEnvelope<BackupTaskDetail>>(`/backup/tasks/${id}`, payload)
  return unwrapApiEnvelope(response.data)
}

export interface TaskRemovalPreview {
  id: number
  name: string
  revision: string
  recordCount: number
  lockedCount: number
  runningCount: number
  sharedCount?: number
  totalSize: number
  blockedBy?: string[]
}

export async function previewTaskRemoval(ids: number[], signal: AbortSignal) {
  const response = await http.post<ApiEnvelope<TaskRemovalPreview[]>>(
    '/backup/tasks/batch/delete-preview',
    { ids },
    { signal },
  )
  const items = unwrapApiEnvelope(response.data)
  const scope = new Set(ids)
  if (
    !items?.length ||
    items.length !== ids.length ||
    !items.every((item) => item.revision && scope.delete(item.id))
  ) {
    throw new Error('Incomplete task removal preview')
  }
  return items
}

export async function deleteBackupTask(id: number, expectedRevision?: string) {
  const response = await http.delete<ApiEnvelope<{ deleted: boolean }>>(`/backup/tasks/${id}`, {
    params: { expectedRevision },
  })
  return unwrapApiEnvelope(response.data)
}

export async function toggleBackupTask(id: number, payload: BackupTaskTogglePayload) {
  const response = await http.put<ApiEnvelope<BackupTaskSummary>>(
    `/backup/tasks/${id}/toggle`,
    payload,
  )
  return unwrapApiEnvelope(response.data)
}

export async function runBackupTask(id: number) {
  const response = await http.post<ApiEnvelope<BackupRecordDetail>>(`/backup/tasks/${id}/run`)
  return unwrapApiEnvelope(response.data)
}

export async function listBackupTaskTags() {
  const response = await http.get<ApiEnvelope<string[] | null>>('/backup/tasks/tags')
  return unwrapApiEnvelope(response.data) ?? []
}

// 批量操作结果
export interface BatchResult {
  id: number
  name?: string
  recordId?: number
  unconfirmed?: boolean
  success: boolean
  error?: string
}

export async function batchToggleTasks(ids: number[], enabled: boolean) {
  const response = await http.post<ApiEnvelope<BatchResult[]>>('/backup/tasks/batch/toggle', {
    ids,
    enabled,
  })
  return unwrapApiEnvelope(response.data) ?? []
}

export async function batchDeleteTasks(ids: number[], expectedRevisions?: Record<number, string>) {
  const response = await http.post<ApiEnvelope<BatchResult[]>>('/backup/tasks/batch/delete', {
    ids,
    expectedRevisions,
  })
  return unwrapApiEnvelope(response.data) ?? []
}

export async function batchRunTasks(ids: number[]) {
  const response = await http.post<ApiEnvelope<BatchResult[]>>('/backup/tasks/batch/run', { ids })
  return unwrapApiEnvelope(response.data) ?? []
}

// 导入/导出 JSON
export interface TaskImportResult {
  position: number
  name: string
  taskId?: number
  success: boolean
  error?: string
  skipped?: boolean
  needsPassword?: boolean
}

/** 导出任务配置为 JSON 文件。ids 为空则导出全部。 */
export async function exportBackupTasks(ids?: number[]): Promise<void> {
  return downloadExport(
    '/backup/tasks/export',
    { ids: ids?.length ? ids.join(',') : undefined },
    `backupx-tasks-${new Date().toISOString().slice(0, 10)}.json`,
  )
}

export async function previewTaskImport(payload: unknown, signal: AbortSignal) {
  const response = await http.post<ApiEnvelope<TaskImportResult[]>>(
    '/backup/tasks/import-preview',
    payload,
    { signal },
  )
  return unwrapApiEnvelope(response.data) ?? []
}

export async function importBackupTasks(payload: unknown) {
  const response = await http.post<ApiEnvelope<TaskImportResult[]>>('/backup/tasks/import', payload)
  return unwrapApiEnvelope(response.data) ?? []
}

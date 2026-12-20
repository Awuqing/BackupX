import { http, type ApiEnvelope, unwrapApiEnvelope } from './http'
import type { BackupLogEvent } from '../types/backup-records'
import type {
  RestoreOptions,
  RestoreSource,
  RestoreRecordDetail,
  RestoreRecordListFilter,
  RestoreRecordSummary,
} from '../types/restore-records'
import { streamLogEvents, type LogStreamHandlers } from './log-stream'

function buildQuery(filter: RestoreRecordListFilter) {
  const query: Record<string, string | number> = {}
  if (filter.taskId) {
    query.taskId = filter.taskId
  }
  if (filter.backupRecordId) {
    query.backupRecordId = filter.backupRecordId
  }
  if (filter.status) {
    query.status = filter.status
  }
  if (filter.dateFrom) {
    query.dateFrom = filter.dateFrom
  }
  if (filter.dateTo) {
    query.dateTo = filter.dateTo
  }
  return query
}

export async function listRestoreRecords(filter: RestoreRecordListFilter = {}) {
  const response = await http.get<ApiEnvelope<RestoreRecordSummary[]>>('/restore/records', {
    params: buildQuery(filter),
  })
  return unwrapApiEnvelope(response.data)
}

export async function getRestoreRecord(id: number, signal?: AbortSignal) {
  const response = await http.get<ApiEnvelope<RestoreRecordDetail>>(`/restore/records/${id}`, {
    signal,
  })
  return unwrapApiEnvelope(response.data)
}

export async function listRestoreSources(id: number, signal: AbortSignal) {
  const response = await http.get<ApiEnvelope<RestoreSource[]>>(
    `/backup/records/${id}/restore-sources`,
    { signal },
  )
  return unwrapApiEnvelope(response.data)
}

// 仅传已确认的选项。省略 sourceTargetId 时继续从各归档的原存储恢复。
export async function startRestoreFromBackup(backupRecordId: number, options: RestoreOptions = {}) {
  const response = await http.post<ApiEnvelope<RestoreRecordDetail>>(
    `/backup/records/${backupRecordId}/restore`,
    options,
  )
  return unwrapApiEnvelope(response.data)
}

export function streamRestoreRecordLogs(
  restoreId: number,
  handlers: LogStreamHandlers<BackupLogEvent>,
) {
  return streamLogEvents(`/api/restore/records/${restoreId}/logs/stream`, handlers)
}

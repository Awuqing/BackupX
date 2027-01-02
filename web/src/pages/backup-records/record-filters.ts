import type {
  BackupRecordPageQuery,
  BackupRecordStatus,
  BackupRecordSummary,
} from '../../types/backup-records'
import type { OperationKind, OperationQuery } from '../../services/operation-records'

export const recordStatuses: BackupRecordStatus[] = ['running', 'success', 'failed', 'deleting']
export const backupKinds: BackupRecordSummary['backupKind'][] = [
  'full',
  'differential',
  'repository',
  'binlog',
]
export const recordPageSizes = [10, 20, 50, 100]

export function positiveId(value: string | null) {
  if (!value || !/^\d+$/.test(value)) return undefined
  const id = Number(value)
  return Number.isSafeInteger(id) && id > 0 ? id : undefined
}

// 趋势由 SQLite 以 UTC 日分组，跳转记录时沿用这两个闭区间边界。
export function recordPageQuery(params: URLSearchParams): BackupRecordPageQuery {
  const nodeId = params.get('nodeId') === '0' ? 0 : positiveId(params.get('nodeId'))
  const from = params.get('from')
  const to = params.get('to')
  const locked = params.get('locked')
  const status = recordStatuses.find((value) => value === params.get('status'))
  const size = Number(params.get('pageSize'))
  return {
    taskId: positiveId(params.get('taskId')),
    nodeId: nodeId != null && nodeId <= 4294967295 ? nodeId : undefined,
    storageTargetId: positiveId(params.get('storageTargetId')),
    additionalTargetId: positiveId(params.get('additionalTargetId')),
    status,
    partial:
      params.get('partial') === 'true' && (!status || status === 'success') ? true : undefined,
    backupKind: backupKinds.find((value) => value === params.get('backupKind')),
    locked: locked === 'true' ? true : locked === 'false' ? false : undefined,
    dateFrom: from ? from + 'T00:00:00Z' : undefined,
    dateTo: to ? to + 'T23:59:59.999999999Z' : undefined,
    q: params.get('q')?.trim() || undefined,
    page: positiveId(params.get('page')) ?? 1,
    pageSize: recordPageSizes.includes(size) ? size : 20,
  }
}

export function operationPageQuery(kind: OperationKind, params: URLSearchParams): OperationQuery {
  const { taskId, nodeId, status, dateFrom, dateTo, page, pageSize } = recordPageQuery(params)
  const query: OperationQuery = {
    kind,
    taskId,
    status,
    dateFrom,
    dateTo,
    page,
    pageSize,
    backupRecordId: positiveId(params.get('backupRecordId')),
  }
  if (kind === 'restore') query.nodeId = nodeId
  if (kind === 'replication') query.destTargetId = positiveId(params.get('destTargetId'))
  return query
}

export function changeRecordFilter(
  params: URLSearchParams,
  changes: Record<string, string | number | undefined>,
) {
  const next = new URLSearchParams(params)
  if (
    !['recordId', 'restoreId', 'verifyId', 'replicationId', 'conflicts', 'page'].some(
      (key) => key in changes,
    )
  )
    next.delete('page')
  for (const [key, value] of Object.entries(changes)) {
    if (value == null || value === '' || (key === 'page' && value === 1)) next.delete(key)
    else next.set(key, String(value))
  }
  return next
}

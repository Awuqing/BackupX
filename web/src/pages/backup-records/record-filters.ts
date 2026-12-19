import type {
  BackupRecordPageQuery,
  BackupRecordStatus,
  BackupRecordSummary,
} from '../../types/backup-records'

export const recordStatuses: BackupRecordStatus[] = ['running', 'success', 'failed']
export const backupKinds: BackupRecordSummary['backupKind'][] = [
  'full',
  'differential',
  'repository',
  'binlog',
]
export const recordPageSizes = [10, 20, 50, 100]

export function positiveId(value: string | null) {
  const id = Number(value)
  return Number.isSafeInteger(id) && id > 0 ? id : undefined
}

// 趋势由 SQLite 以 UTC 日分组，跳转记录时沿用这两个闭区间边界。
export function recordPageQuery(params: URLSearchParams): BackupRecordPageQuery {
  const from = params.get('from')
  const to = params.get('to')
  const locked = params.get('locked')
  const size = Number(params.get('pageSize'))
  return {
    taskId: positiveId(params.get('taskId')),
    storageTargetId: positiveId(params.get('storageTargetId')),
    status: recordStatuses.find((value) => value === params.get('status')),
    backupKind: backupKinds.find((value) => value === params.get('backupKind')),
    locked: locked === 'true' ? true : locked === 'false' ? false : undefined,
    dateFrom: from ? from + 'T00:00:00Z' : undefined,
    dateTo: to ? to + 'T23:59:59.999999999Z' : undefined,
    q: params.get('q')?.trim() || undefined,
    page: positiveId(params.get('page')) ?? 1,
    pageSize: recordPageSizes.includes(size) ? size : 20,
  }
}

export function changeRecordFilter(
  params: URLSearchParams,
  changes: Record<string, string | number | undefined>,
) {
  const next = new URLSearchParams(params)
  if (!('recordId' in changes) && !('page' in changes)) next.delete('page')
  for (const [key, value] of Object.entries(changes)) {
    if (value == null || value === '' || (key === 'page' && value === 1)) next.delete(key)
    else next.set(key, String(value))
  }
  return next
}

import type { AuditListParams } from '../../services/audit'
import type { AuditLog } from '../../types/audit'
import { positiveId, recordPageSizes } from '../backup-records/record-filters'

const fields = [
  'category',
  'action',
  'username',
  'clientIp',
  'targetType',
  'targetId',
  'keyword',
  'from',
  'to',
] as const
export type AuditFilters = Partial<Record<(typeof fields)[number], string>>
export const auditExportLimit = 10000

export function auditFilters(params: URLSearchParams) {
  const filters: AuditFilters = {}
  for (const key of fields) {
    const value = params.get(key)?.trim()
    if (value) filters[key] = value
  }
  return filters
}

// datetime-local 的数值按 UTC 墙钟时间读写，不使用浏览器时区偏移。
function utcSecond(text: string) {
  const value = text.length === 16 ? text + ':00' : text
  if (!/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d$/.test(value)) return
  const date = new Date(value + 'Z')
  if (!Number.isFinite(date.getTime()) || date.toISOString().slice(0, 19) !== value) return
  return value
}

export function auditRange(days: number, now = new Date()) {
  const start = new Date(now)
  start.setUTCDate(now.getUTCDate() - days + 1)
  return {
    from: start.toISOString().slice(0, 10) + 'T00:00:00',
    to: now.toISOString().slice(0, 10) + 'T23:59:59',
  }
}

export function auditQuery(params: URLSearchParams) {
  const { from, to, ...values } = auditFilters(params)
  const start = from && utcSecond(from)
  const end = to && utcSecond(to)
  if ((from && !start) || (to && !end) || (start && end && start > end)) return
  const size = Number(params.get('pageSize'))
  const pageSize = recordPageSizes.includes(size) ? size : 20
  const requested = positiveId(params.get('page')) ?? 1
  const page = Number.isSafeInteger((requested - 1) * pageSize) ? requested : 1
  const filters: Omit<AuditListParams, 'limit' | 'offset'> = {
    ...values,
    dateFrom: start && start + 'Z',
    dateTo: end && end + '.999999999Z',
  }
  return {
    page,
    pageSize,
    filters,
    list: { ...filters, limit: pageSize, offset: (page - 1) * pageSize },
  }
}

export function auditTarget(
  { targetType, targetId, action }: Pick<AuditLog, 'targetType' | 'targetId' | 'action'>,
  admin = false,
) {
  const id = positiveId(targetId)
  if (!id || action === 'delete' || action === 'batch_delete') return
  switch (targetType) {
    case 'backup_task':
      return '/backup/tasks?taskId=' + id
    case 'backup_record':
      return '/backup/records?recordId=' + id
    case 'node':
      return '/nodes?nodeId=' + id
    case 'storage_target':
      return '/storage-targets?storageTargetId=' + id
    case 'notification':
      return '/settings/notifications?notificationId=' + id
    case 'task_template':
      return '/task-templates?templateId=' + id
    case 'user':
      return admin ? '/admin/users?userId=' + id : undefined
    case 'api_key':
      return admin && action !== 'revoke' ? '/admin/api-keys?keyId=' + id : undefined
  }
}

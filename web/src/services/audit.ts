import { http, type ApiEnvelope, unwrapApiEnvelope } from './http'
import { downloadExport } from './download'
import type { AuditLogListResult } from '../types/audit'

export interface AuditListParams {
  category?: string
  action?: string
  username?: string
  targetType?: string
  clientIp?: string
  targetId?: string
  keyword?: string
  dateFrom?: string
  dateTo?: string
  limit?: number
  offset?: number
}

export async function listAuditLogs(params: AuditListParams, signal?: AbortSignal) {
  const response = await http.get<ApiEnvelope<AuditLogListResult>>('/audit-logs', {
    params,
    signal,
  })
  return unwrapApiEnvelope(response.data)
}

export async function exportAuditLogs(params: Omit<AuditListParams, 'offset' | 'limit'>) {
  return downloadExport(
    '/audit-logs/export',
    params,
    `backupx-audit-${new Date().toISOString().slice(0, 10)}.csv`,
  )
}

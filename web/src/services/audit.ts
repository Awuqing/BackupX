import { http, type ApiEnvelope, unwrapApiEnvelope } from './http'
import { downloadExport } from './download'
import type { AuditLogListResult } from '../types/audit'

export interface AuditWebhookStatus {
  enabled: boolean
  signed: boolean
  encrypted: boolean
  unavailable: boolean
  revision: string
  updatedAt?: string
}

export type AuditWebhookUpdate = { expectedRevision: string } & (
  | { mode: 'disabled' }
  | { mode: 'signed'; url: string; secret: string }
  | { mode: 'unsigned'; url: string }
)

export async function fetchAuditWebhook(signal: AbortSignal) {
  const response = await http.get<ApiEnvelope<AuditWebhookStatus>>('/settings/audit-webhook', {
    signal,
  })
  return unwrapApiEnvelope(response.data)
}

export async function updateAuditWebhook(input: AuditWebhookUpdate) {
  await http.put('/settings/audit-webhook', input)
}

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

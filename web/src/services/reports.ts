import { downloadExport } from './download'
import { http, type ApiEnvelope, unwrapApiEnvelope } from './http'
import type { ComplianceReport, ReportFilters } from '../types/reports'

export async function fetchComplianceReport(days = 30, signal?: AbortSignal) {
  const response = await http.get<ApiEnvelope<ComplianceReport>>('/reports/compliance', {
    params: { days },
    signal,
  })
  return unwrapApiEnvelope(response.data)
}

export async function downloadComplianceCSV(days = 30, filters: ReportFilters = {}) {
  return downloadExport(
    '/reports/compliance/export',
    { ...filters, days },
    `backupx-compliance-${days}d.csv`,
  )
}

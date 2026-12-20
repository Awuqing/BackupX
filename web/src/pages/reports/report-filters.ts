import type { ComplianceTaskRow, ReportFilters } from '../../types/reports'

export const ranges = [7, 30, 90, 180, 365]
export const risks = ['at_risk', 'ok', 'not_applicable'] as const
export const checks = ['failed', 'missing', 'running', 'success', 'no_backup'] as const

export function reportQuery(params: URLSearchParams) {
  const days = Number(params.get('days'))
  return {
    days: ranges.includes(days) ? days : 30,
    risk: risks.find((item) => item === params.get('risk')),
    verification: checks.find((item) => item === params.get('verification')),
    q: (params.get('q') || '').slice(0, 128),
  }
}
export function evidence(row: ComplianceTaskRow) {
  return row.lastSuccessAt ? row.verificationStatus || 'missing' : 'no_backup'
}
export function filterRows(items: ComplianceTaskRow[], filters: ReportFilters) {
  const q = filters.q?.trim().toLowerCase()
  return items.filter((row) => {
    if (filters.risk && row.risk !== filters.risk) return false
    if (filters.verification && evidence(row) !== filters.verification) return false
    if (!q) return true
    if (q.startsWith('#')) return q === '#' + row.taskId
    return [row.taskName, row.type, row.nodeName, row.nodePoolTag].some((text) =>
      text?.toLowerCase().includes(q),
    )
  })
}

import { http, type ApiEnvelope, unwrapApiEnvelope } from './http'
import type {
  BackupTimelinePoint,
  BreakdownStats,
  ClusterOverview,
  DashboardStats,
  NodePerformance,
  SLAComplianceReport,
} from '../types/dashboard'

export async function fetchDashboardStats(signal?: AbortSignal) {
  const response = await http.get<ApiEnvelope<DashboardStats>>('/dashboard/stats', { signal })
  return unwrapApiEnvelope(response.data)
}

export async function fetchDashboardTimeline(days = 30, signal?: AbortSignal) {
  const response = await http.get<ApiEnvelope<BackupTimelinePoint[]>>('/dashboard/timeline', {
    params: { days, calendar: true },
    signal,
  })
  return unwrapApiEnvelope(response.data)
}

export async function fetchDashboardSLA(signal?: AbortSignal) {
  const response = await http.get<ApiEnvelope<SLAComplianceReport>>('/dashboard/sla', { signal })
  return unwrapApiEnvelope(response.data)
}

export async function fetchDashboardCluster(signal?: AbortSignal) {
  const response = await http.get<ApiEnvelope<ClusterOverview>>('/dashboard/cluster', { signal })
  return unwrapApiEnvelope(response.data)
}

export async function fetchDashboardBreakdown(days = 30) {
  const response = await http.get<ApiEnvelope<BreakdownStats>>('/dashboard/breakdown', {
    params: { days },
  })
  return unwrapApiEnvelope(response.data)
}

export async function fetchDashboardNodePerformance(days = 30, signal?: AbortSignal) {
  const response = await http.get<ApiEnvelope<NodePerformance[]>>('/dashboard/node-performance', {
    params: { days },
    signal,
  })
  return unwrapApiEnvelope(response.data) ?? []
}

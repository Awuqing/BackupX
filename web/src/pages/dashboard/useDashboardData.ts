import { useCallback, useEffect, useState } from 'react'
import { listBackupTasks } from '../../services/backup-tasks'
import {
  fetchDashboardCluster,
  fetchDashboardNodePerformance,
  fetchDashboardSLA,
  fetchDashboardStats,
  fetchDashboardTimeline,
} from '../../services/dashboard'
import { backupEvents, useEventRefresh } from '../../hooks/useEventRefresh'

type Loader<T> = (signal: AbortSignal) => Promise<T>
interface Resource<T> {
  source: Loader<T>
  loading: boolean
  failed: boolean
  data?: T
  updatedAt?: number
}

// 同一数据源刷新时保留已有内容。时间范围切换和请求失败后不显示旧统计。
function useResource<T>(source: Loader<T>, revision: number) {
  const [state, setState] = useState<Resource<T>>()
  useEffect(() => {
    const controller = new AbortController()
    setState((prev) => ({
      ...(prev?.source === source ? prev : {}),
      source,
      loading: true,
      failed: false,
    }))
    void source(controller.signal).then(
      (data) => {
        if (!controller.signal.aborted) {
          setState({ source, loading: false, failed: false, data, updatedAt: Date.now() })
        }
      },
      () => {
        if (!controller.signal.aborted) setState({ source, loading: false, failed: true })
      },
    )
    return () => controller.abort()
  }, [source, revision])
  return state?.source === source
    ? state
    : ({ source, loading: true, failed: false } as Resource<T>)
}

const dashboardEvents = new Set([
  ...backupEvents,
  'restore_success',
  'restore_failed',
  'verify_failed',
  'sla_violation',
  'storage_unhealthy',
  'storage_capacity_warning',
  'agent_outdated',
])

export function useDashboardData(days: number) {
  const [revision, setRevision] = useState(0)
  const refresh = useCallback(() => setRevision((value) => value + 1), [])
  const loadTimeline = useCallback(
    (signal: AbortSignal) => fetchDashboardTimeline(days, signal),
    [days],
  )
  const stats = useResource(fetchDashboardStats, revision)
  const tasks = useResource(listBackupTasks, revision)
  const timeline = useResource(loadTimeline, revision)
  const sla = useResource(fetchDashboardSLA, revision)
  const cluster = useResource(fetchDashboardCluster, revision)

  useEventRefresh(dashboardEvents, refresh, 60_000)

  const resources = [stats, tasks, timeline, sla, cluster]
  return {
    stats,
    tasks,
    timeline,
    sla,
    cluster,
    revision,
    refresh,
    loading: resources.some((item) => item.loading),
    failed: resources.some((item) => item.failed),
  }
}

const loadPerformance = (signal: AbortSignal) => fetchDashboardNodePerformance(30, signal)

export function useNodePerformance(revision: number) {
  return useResource(loadPerformance, revision)
}

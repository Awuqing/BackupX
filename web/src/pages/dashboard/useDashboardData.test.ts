import { act, cleanup, renderHook, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import {
  fetchDashboardTimeline,
  fetchDashboardStats,
  fetchDashboardSLA,
} from '../../services/dashboard'
import { useEventStore } from '../../stores/events'
import { useDashboardData } from './useDashboardData'

vi.mock('../../services/backup-tasks', () => ({ listBackupTasks: async () => [] }))
vi.mock('../../services/dashboard', () => ({
  fetchDashboardStats: vi.fn(async () => ({ totalTasks: 7 })),
  fetchDashboardSLA: vi.fn(async () => ({ violated: 0 })),
  fetchDashboardCluster: async () => ({}),
  fetchDashboardTimeline: vi.fn(async () => []),
}))

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  useEventStore.getState().clear()
  vi.clearAllMocks()
})

it('keeps healthy panels when one source fails and retries it', async () => {
  vi.mocked(fetchDashboardSLA).mockRejectedValueOnce(new Error('unavailable'))
  const { result } = renderHook(() => useDashboardData(7))
  await waitFor(() => expect(result.current.loading).toBe(false))
  expect(result.current.stats.data?.totalTasks).toBe(7)
  expect(result.current.sla.failed).toBe(true)
  expect(result.current.sla.data).toBeUndefined()
  act(result.current.refresh)
  await waitFor(() => expect(result.current.sla.data?.violated).toBe(0))
})

it('aborts superseded timelines without fetching unrelated panels', async () => {
  vi.mocked(fetchDashboardTimeline).mockImplementationOnce(() => new Promise(() => {}))
  const { result, rerender } = renderHook((days: number) => useDashboardData(days), {
    initialProps: 30,
  })
  const signal = vi.mocked(fetchDashboardTimeline).mock.calls[0][1]
  rerender(7)
  await waitFor(() => expect(result.current.timeline.loading).toBe(false))
  expect(signal?.aborted).toBe(true)
  expect(fetchDashboardStats).toHaveBeenCalledTimes(1)
  expect(fetchDashboardTimeline).toHaveBeenLastCalledWith(7, expect.any(AbortSignal))
})

it('coalesces event bursts and cancels pending refreshes on unmount', async () => {
  vi.useFakeTimers()
  const { unmount } = renderHook(() => useDashboardData(7))
  const emit = () =>
    useEventStore
      .getState()
      .addEvent({ type: 'backup_failed', title: '', body: '', timestamp: 'now' })
  await act(async () => {
    emit()
    await vi.advanceTimersByTimeAsync(300)
    emit()
    await vi.advanceTimersByTimeAsync(499)
  })
  expect(fetchDashboardStats).toHaveBeenCalledTimes(1)
  await act(async () => {
    await vi.advanceTimersByTimeAsync(1)
  })
  expect(fetchDashboardStats).toHaveBeenCalledTimes(2)
  emit()
  unmount()
  await vi.advanceTimersByTimeAsync(61_000)
  expect(fetchDashboardStats).toHaveBeenCalledTimes(2)
})

import { act, cleanup, renderHook, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import {
  getStorageTargetUsage,
  getStorageTargetCapacity,
  listStorageTargets,
  type StorageTargetUsage,
} from '../../services/storage-targets'
import type { StorageTargetSummary } from '../../types/storage-targets'
import { useTargetInventory } from './useTargetInventory'

vi.mock('../../services/storage-targets', () => ({
  listStorageTargets: vi.fn(),
  getStorageTargetUsage: vi.fn(),
  getStorageTargetCapacity: vi.fn(),
}))
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

const targets = Array.from(
  { length: 6 },
  (_, index) => ({ id: index + 1, enabled: index !== 4 }) as StorageTargetSummary,
)
function usage(id: number): StorageTargetUsage {
  return { targetId: id, targetName: 'mock', recordCount: 2, totalSize: 24 }
}

it('shows metadata immediately, limits concurrency and retries a single failure', async () => {
  vi.mocked(listStorageTargets).mockResolvedValue(targets)
  const finish = new Map<number, (value: StorageTargetUsage) => void>()
  vi.mocked(getStorageTargetUsage).mockImplementation(
    (id) => new Promise((resolve) => finish.set(id, resolve)),
  )
  const { result, unmount } = renderHook(() => useTargetInventory())
  await waitFor(() => expect(result.current.loading).toBe(false))
  expect(result.current.targets).toHaveLength(6)
  expect(Array.from(finish.keys())).toEqual([1, 2, 3])
  vi.mocked(getStorageTargetUsage).mockRejectedValueOnce(new Error('offline'))
  await act(async () => {
    finish.get(2)?.(usage(2))
  })
  expect(result.current.usage[2]).toEqual(usage(2))
  expect(result.current.usage[4]).toBeNull()
  expect(Array.from(finish.keys())).toEqual([1, 2, 3, 6])
  vi.mocked(getStorageTargetUsage).mockResolvedValueOnce(usage(4))
  await act(async () => {
    result.current.retry(4)
  })
  expect(result.current.usage[4]).toEqual(usage(4))
  expect(listStorageTargets).toHaveBeenCalledOnce()
  unmount()
  expect(vi.mocked(getStorageTargetUsage).mock.calls[0][1]?.aborted).toBe(true)
})

it('discards late capacity responses after a refreshed inventory', async () => {
  vi.mocked(listStorageTargets).mockResolvedValueOnce(targets.slice(0, 1)).mockResolvedValueOnce([])
  let finish: (value: StorageTargetUsage) => void = () => {}
  vi.mocked(getStorageTargetUsage).mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve
      }),
  )
  const { result } = renderHook(() => useTargetInventory())
  await waitFor(() => expect(result.current.targets).toHaveLength(1))
  await act(result.current.refresh)
  await act(async () => finish(usage(1)))
  expect(result.current.usage).toEqual({})
  expect(result.current.targets).toEqual([])
})

it('keeps recorded usage available when capacity is offline or a target is disabled', async () => {
  const recorded = { recordCount: 1, additionalCount: 2, replicaCount: 3, totalSize: 1024 }
  vi.mocked(listStorageTargets).mockResolvedValue([
    { ...targets[0], recorded },
    { ...targets[4], recorded },
  ])
  vi.mocked(getStorageTargetCapacity)
    .mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValueOnce({ diskUsage: { total: 2048 } })
  const { result } = renderHook(() => useTargetInventory())
  await waitFor(() =>
    expect(result.current.usage[1]).toMatchObject({ ...recorded, capacityFailed: true }),
  )
  expect(listStorageTargets).toHaveBeenCalledWith(expect.any(AbortSignal), true)
  expect(getStorageTargetUsage).not.toHaveBeenCalled()
  expect(getStorageTargetCapacity).toHaveBeenCalledOnce()
  expect(result.current.usage[5]).toMatchObject({ ...recorded, capacityPending: false })
  await act(async () => result.current.retry(1))
  expect(result.current.usage[1]).toMatchObject({ ...recorded, diskUsage: { total: 2048 } })
  expect(result.current.usage[1]?.capacityFailed).toBeFalsy()
})

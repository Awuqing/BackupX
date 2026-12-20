import { useCallback, useEffect, useRef, useState } from 'react'
import {
  getStorageTargetUsage,
  getStorageTargetCapacity,
  listStorageTargets,
  type StorageTargetUsage,
} from '../../services/storage-targets'
import type { StorageTargetSummary } from '../../types/storage-targets'
import { resolveErrorMessage } from '../../utils/error'

const concurrency = 3

// 未返回的请求、失败的请求与查询成功但没有物理容量的目标要区分显示。
export type TargetUsage =
  (StorageTargetUsage & { capacityPending?: boolean; capacityFailed?: boolean }) | null | undefined

function recordedUsage(target: StorageTargetSummary) {
  return target.recorded
    ? { ...target.recorded, targetId: target.id, targetName: target.name }
    : undefined
}

export function useTargetInventory() {
  const [targets, setTargets] = useState<StorageTargetSummary[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [usage, setUsage] = useState<Record<number, TargetUsage>>({})
  const current = useRef<AbortController>()

  const fetchUsage = useCallback(async (target: StorageTargetSummary, signal: AbortSignal) => {
    const { id } = target
    const recorded = recordedUsage(target)
    try {
      const value = recorded
        ? { ...recorded, ...(await getStorageTargetCapacity(id, signal)) }
        : await getStorageTargetUsage(id, signal)
      if (!signal.aborted) setUsage((prev) => ({ ...prev, [id]: value }))
    } catch {
      if (!signal.aborted)
        setUsage((prev) => ({
          ...prev,
          [id]: recorded ? { ...recorded, capacityFailed: true } : null,
        }))
    }
  }, [])

  const refresh = useCallback(async () => {
    current.current?.abort()
    const controller = new AbortController()
    current.current = controller
    const { signal } = controller
    setLoading(true)
    setError('')
    try {
      const result = await listStorageTargets(signal, true)
      if (signal.aborted) return
      setTargets(result)
      const initial: Record<number, TargetUsage> = {}
      for (const item of result) {
        const recorded = recordedUsage(item)
        if (recorded) initial[item.id] = { ...recorded, capacityPending: item.enabled }
      }
      setUsage(initial)
      // 先展示元数据，最多同时发起三次远端容量查询，逐行显示已返回的数据。
      const queue = result.filter((item) => item.enabled)
      let next = 0
      async function worker() {
        while (!signal.aborted && next < queue.length) {
          await fetchUsage(queue[next++], signal)
        }
      }
      for (let i = 0; i < Math.min(queue.length, concurrency); i++) void worker()
    } catch (reason) {
      if (!signal.aborted) {
        setTargets([])
        setUsage({})
        setError(resolveErrorMessage(reason))
      }
    } finally {
      if (!signal.aborted) setLoading(false)
    }
  }, [fetchUsage])

  useEffect(() => {
    void refresh()
    function onReturn() {
      if (document.visibilityState === 'visible') void refresh()
    }
    document.addEventListener('visibilitychange', onReturn)
    return () => {
      current.current?.abort()
      document.removeEventListener('visibilitychange', onReturn)
    }
  }, [refresh])

  function retry(id: number) {
    const signal = current.current?.signal
    const item = targets.find((target) => target.id === id)
    if (item?.enabled && signal && !signal.aborted) {
      const recorded = recordedUsage(item)
      setUsage((prev) => ({
        ...prev,
        [id]: recorded ? { ...recorded, capacityPending: true } : undefined,
      }))
      void fetchUsage(item, signal)
    }
  }

  function updateFavorite(target: StorageTargetSummary) {
    setTargets((prev) =>
      prev
        .map((item) => (item.id === target.id ? { ...item, starred: target.starred } : item))
        .sort((a, b) => Number(b.starred) - Number(a.starred)),
    )
  }
  return { targets, loading, error, usage, refresh, retry, updateFavorite }
}

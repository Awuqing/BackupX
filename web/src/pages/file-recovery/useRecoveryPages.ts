import { useCallback, useEffect, useRef, useState } from 'react'
import type { CursorPage } from '../../types/file-recovery'
import { resolveErrorMessage } from '../../utils/error'

type Loader<T> = (beforeId: number | undefined, signal: AbortSignal) => Promise<CursorPage<T>>
type PageState<T> = CursorPage<T> & { load: Loader<T>; loading: boolean; error?: string }

// 恢复点与文件历史共享游标加载逻辑。翻页失败保留已有记录，切换任务则立即隐藏旧结果。
export function useRecoveryPages<T>(load: Loader<T>) {
  const [page, setPage] = useState<PageState<T>>()
  const request = useRef<AbortController>()
  const fetchPage = useCallback(
    async (beforeId?: number) => {
      request.current?.abort()
      const controller = new AbortController()
      request.current = controller
      setPage((prev) =>
        beforeId && prev?.load === load
          ? { ...prev, loading: true, error: undefined }
          : { items: [], loading: true, load },
      )
      try {
        const next = await load(beforeId, controller.signal)
        if (controller.signal.aborted) return
        setPage((prev) => ({
          load,
          loading: false,
          nextBeforeId: next.nextBeforeId,
          items: beforeId && prev?.load === load ? [...prev.items, ...next.items] : next.items,
        }))
      } catch (error) {
        if (controller.signal.aborted) return
        setPage((prev) => ({
          load,
          loading: false,
          items: prev?.items ?? [],
          nextBeforeId: beforeId,
          error: resolveErrorMessage(error),
        }))
      }
    },
    [load],
  )
  useEffect(() => {
    void fetchPage()
    return () => request.current?.abort()
  }, [fetchPage])

  const active = page?.load === load ? page : undefined
  return {
    items: active?.items ?? [],
    loading: active?.loading ?? true,
    error: active?.error,
    hasMore: !!active?.nextBeforeId,
    loadMore: () => {
      if (active && !active.loading && (active.nextBeforeId || active.error))
        void fetchPage(active.nextBeforeId)
    },
    refresh: () => void fetchPage(),
  }
}

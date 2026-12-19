import { useCallback, useEffect, useState } from 'react'
import { useEventRefresh } from '../../hooks/useEventRefresh'
import type { RecordPage } from '../../types/backup-records'
import { resolveErrorMessage } from '../../utils/error'

// 查询只包含列表过滤条件。打开记录详情时复用原页，改变过滤条件则取消前一请求。
export function useRecordPage<Q, T>(
  query: Q,
  load: (query: Q, signal: AbortSignal) => Promise<RecordPage<T>>,
  events: ReadonlySet<string>,
  failure: string,
) {
  const [response, setResponse] = useState<{ query: Q; page: RecordPage<T> }>()
  const [reload, setReload] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const refresh = useCallback(() => setReload((version) => version + 1), [])
  const result = response && response.query === query ? response.page : undefined
  useEventRefresh(events, refresh, result?.counts.running ? 15_000 : undefined)

  useEffect(() => {
    const controller = new AbortController()
    setLoading(true)
    setError('')
    void load(query, controller.signal)
      .then((page) => {
        if (!controller.signal.aborted) setResponse({ query, page })
      })
      .catch((reason) => {
        if (controller.signal.aborted) return
        setResponse(undefined)
        setError(resolveErrorMessage(reason, failure))
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [query, load, reload, failure])
  return { result, loading, error, refresh }
}

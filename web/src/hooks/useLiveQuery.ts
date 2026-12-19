import { useCallback, useEffect, useState } from 'react'
import { useEventRefresh } from './useEventRefresh'
import { resolveErrorMessage } from '../utils/error'

// 用稳定的查询条件标记结果。同一查询刷新时保留数据，切换查询时取消旧请求并隐藏过期内容。
export function useLiveQuery<Q, T>(
  query: Q,
  load: (query: Q, signal: AbortSignal) => Promise<T>,
  events: ReadonlySet<string>,
  failure: string,
  pollWhile?: (result: T) => boolean,
) {
  const [response, setResponse] = useState<{ query: Q; data: T }>()
  const [reload, setReload] = useState(0)
  const [loading, setLoading] = useState(true)
  // 只保留错误内容。界面语言变化时更新兜底提示，不打断当前请求。
  const [message, setMessage] = useState<string>()
  const error = message === undefined ? '' : message || failure
  const refresh = useCallback(() => setReload((version) => version + 1), [])
  const result = response && response.query === query ? response.data : undefined
  useEventRefresh(events, refresh, !loading && result && pollWhile?.(result) ? 15_000 : undefined)

  useEffect(() => {
    const controller = new AbortController()
    setLoading(true)
    setMessage(undefined)
    void load(query, controller.signal)
      .then((data) => {
        if (!controller.signal.aborted) setResponse({ query, data })
      })
      .catch((reason) => {
        if (controller.signal.aborted) return
        setResponse(undefined)
        setMessage(resolveErrorMessage(reason, ''))
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [query, load, reload])
  return { result, loading, error, refresh }
}

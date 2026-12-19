import { useEffect, useRef } from 'react'
import { useEventStore } from '../stores/events'

export const backupEvents = new Set(['backup_success', 'backup_failed'])
export const verificationEvents = new Set(['verify_success', 'verify_failed'])
export const replicationEvents = new Set(['replication_success', 'replication_failed'])

// 各页面共享事件中心的连接。合并短时间内的连续事件，隐藏时暂停，返回页面时补刷一次。
export function useEventRefresh(
  types: ReadonlySet<string>,
  refresh: () => void,
  intervalMs?: number,
) {
  const callback = useRef(refresh)
  callback.current = refresh
  useEffect(() => {
    let pending: number | undefined
    const refreshVisible = () => {
      window.clearTimeout(pending)
      if (!document.hidden) callback.current()
    }
    const unsubscribe = useEventStore.subscribe((state, previous) => {
      const event = state.events[0]
      if (!event || event.id === previous.events[0]?.id || !types.has(event.type)) return
      window.clearTimeout(pending)
      if (!document.hidden) pending = window.setTimeout(refreshVisible, 500)
    })
    document.addEventListener('visibilitychange', refreshVisible)
    const interval = intervalMs ? window.setInterval(refreshVisible, intervalMs) : undefined
    return () => {
      document.removeEventListener('visibilitychange', refreshVisible)
      window.clearTimeout(pending)
      window.clearInterval(interval)
      unsubscribe()
    }
  }, [types, intervalMs])
}

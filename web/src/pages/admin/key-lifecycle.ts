import { useEffect, useState } from 'react'
import type { ApiKeySummary } from '../../services/api-keys'

export type ApiKeyStatus = 'active' | 'disabled' | 'expired'
const week = 7 * 24 * 60 * 60 * 1000

export function resolveApiKeyStatus(item: ApiKeySummary, now: number): ApiKeyStatus {
  if (item.expiresAt && !(Date.parse(item.expiresAt) > now)) return 'expired'
  return item.disabled ? 'disabled' : 'active'
}

export function keyViews(now: number) {
  const active = (item: ApiKeySummary) => resolveApiKeyStatus(item, now) === 'active'
  return {
    active,
    disabled: (item: ApiKeySummary) => resolveApiKeyStatus(item, now) === 'disabled',
    expired: (item: ApiKeySummary) => resolveApiKeyStatus(item, now) === 'expired',
    expiring: (item: ApiKeySummary) =>
      active(item) && !!item.expiresAt && Date.parse(item.expiresAt) <= now + week,
    unlimited: (item: ApiKeySummary) => active(item) && !item.expiresAt,
    unused: (item: ApiKeySummary) => !item.lastUsedAt,
  }
}

// 跨过到期或临期边界时仅更新本地显示，切回页面后重新校时。
export function useKeyClock(items?: ApiKeySummary[]) {
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    if (!items) return
    let timer: number | undefined
    function update() {
      window.clearTimeout(timer)
      if (document.hidden) return
      const current = Date.now()
      setNow(current)
      let next = Infinity
      for (const item of items ?? []) {
        if (!item.expiresAt) continue
        const end = Date.parse(item.expiresAt)
        if (end > current)
          next = Math.min(next, !item.disabled && end - current > week ? end - week : end)
      }
      if (Number.isFinite(next))
        timer = window.setTimeout(update, Math.min(next - current, 24 * 60 * 60 * 1000))
    }
    document.addEventListener('visibilitychange', update)
    update()
    return () => {
      window.clearTimeout(timer)
      document.removeEventListener('visibilitychange', update)
    }
  }, [items])
  return now
}

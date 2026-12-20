import { useEffect, useState } from 'react'

export function secondsLeft(expiresAt: string, now = Date.now()) {
  const end = Date.parse(expiresAt)
  return Number.isFinite(end) ? Math.max(0, Math.ceil((end - now) / 1000)) : 0
}

export function formatRemaining(seconds: number) {
  const hours = Math.floor(seconds / 3600)
  const minutes = Math.floor(seconds / 60) % 60
  const pad = (n: number) => String(n).padStart(2, '0')
  return [...(hours ? [String(hours), pad(minutes)] : [String(minutes)]), pad(seconds % 60)].join(
    ':',
  )
}

// 同一批命令共用一个计时器。重签或切回页面时立即校时，最后一条到期后停止计时。
export function useInstallClock(links: string | readonly { expiresAt: string }[]) {
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    const deadlines =
      typeof links === 'string'
        ? [Date.parse(links)]
        : links.map(({ expiresAt }) => Date.parse(expiresAt))
    let timer: number | undefined
    function update() {
      window.clearTimeout(timer)
      if (document.hidden) return
      const current = Date.now()
      setNow(current)
      let delay = Infinity
      for (const deadline of deadlines) {
        if (deadline > current) delay = Math.min(delay, deadline - current)
      }
      if (Number.isFinite(delay)) timer = window.setTimeout(update, Math.min(delay, 1000))
    }
    document.addEventListener('visibilitychange', update)
    update()
    return () => {
      window.clearTimeout(timer)
      document.removeEventListener('visibilitychange', update)
    }
  }, [links])
  return now
}

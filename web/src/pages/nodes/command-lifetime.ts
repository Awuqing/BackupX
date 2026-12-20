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

// 同一批命令共用一个计时器，切回页面立即按系统时间校正。
export function useInstallClock() {
  const [now, setNow] = useState(Date.now)
  useEffect(() => {
    let timer: number | undefined
    function update() {
      window.clearTimeout(timer)
      if (document.hidden) return
      setNow(Date.now())
      timer = window.setTimeout(update, 1000)
    }
    document.addEventListener('visibilitychange', update)
    update()
    return () => {
      window.clearTimeout(timer)
      document.removeEventListener('visibilitychange', update)
    }
  }, [])
  return now
}

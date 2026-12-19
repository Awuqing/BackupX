import { useEffect, useRef, useState } from 'react'
import { useAuthStore } from '../stores/auth'

export interface SystemEvent {
  type: string
  title: string
  body: string
  fields?: Record<string, unknown>
  timestamp: string
}

export type EventHandler = (event: SystemEvent) => void
type Connection = 'connecting' | 'connected' | 'reconnecting' | 'unavailable'

// 用 fetch 传递 Authorization，避免把令牌写入 URL。
export function useEventStream(handler: EventHandler, types?: readonly string[]) {
  const handlerRef = useRef(handler)
  handlerRef.current = handler
  const token = useAuthStore((s) => s.token)
  const typesKey = types ? [...types].sort().join(',') : undefined
  const [connection, setConnection] = useState<Connection>('connecting')

  useEffect(() => {
    if (!token) return
    const allowed = typesKey === undefined ? undefined : new Set(typesKey.split(','))
    let active = true
    let controller: AbortController | undefined
    let timer: number | undefined
    let backoff = 1000
    const current = () => active && token === useAuthStore.getState().token

    async function connect() {
      if (!current()) return
      controller = new AbortController()
      const started = Date.now()
      try {
        const response = await fetch('/api/events/stream', {
          headers: { Authorization: `Bearer ${token}` },
          signal: controller.signal,
        })
        if (!current()) return
        if ([204, 401, 403].includes(response.status)) {
          setConnection('unavailable')
          return
        }
        if (!response.ok || !response.body) throw new Error('SSE unavailable')
        setConnection('connected')
        const reader = response.body.getReader()
        const decoder = new TextDecoder()
        let buffer = ''
        while (current()) {
          const { value, done } = await reader.read()
          if (done || !current()) break
          buffer += decoder.decode(value, { stream: true })
          let boundary
          while ((boundary = /\r?\n\r?\n/.exec(buffer))) {
            const event = parseFrame(buffer.slice(0, boundary.index))
            buffer = buffer.slice(boundary.index + boundary[0].length)
            if (!event || (allowed && !allowed.has(event.type))) continue
            if (!current()) return
            handlerRef.current(event)
          }
        }
      } catch {
        // 代理正常关闭流和网络错误走同一重连路径。
      } finally {
        controller.abort()
      }
      if (!current()) return
      setConnection('reconnecting')
      // 服务端每 25 秒发送心跳，短连接反复关闭时不要重置退避。
      if (Date.now() - started >= 25_000) backoff = 1000
      timer = window.setTimeout(connect, backoff)
      backoff = Math.min(backoff * 2, 30_000)
    }
    setConnection('connecting')
    void connect()
    return () => {
      active = false
      controller?.abort()
      window.clearTimeout(timer)
    }
  }, [token, typesKey])
  return token ? connection : 'unavailable'
}

function parseFrame(frame: string): SystemEvent | null {
  const data: string[] = []
  let eventType = ''
  for (const line of frame.split(/\r?\n/)) {
    if (line.startsWith('event:')) eventType = line.slice(6).trim()
    if (line.startsWith('data:')) data.push(line.slice(5).trimStart())
  }
  if (!data.length) return null
  try {
    const value = JSON.parse(data.join('\n'))
    const type = value?.type || eventType
    if (typeof type !== 'string' || !type || typeof value?.timestamp !== 'string') return null
    return {
      type,
      title: typeof value.title === 'string' ? value.title : '',
      body: typeof value.body === 'string' ? value.body : '',
      fields: value.fields,
      timestamp: value.timestamp,
    }
  } catch {
    return null
  }
}

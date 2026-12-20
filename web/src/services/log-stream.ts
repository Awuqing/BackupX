import i18n from '../i18n'
import { resolveErrorMessage } from '../utils/error'
import { getAccessToken } from './http'

interface CompletionEvent {
  completed: boolean
}

export interface LogStreamHandlers<T> {
  onEvent: (event: T) => void
  onDone?: () => void
  onError?: (message: string) => void
}

function parseLogEvent<T>(frame: string) {
  const payloadLine = frame.split(/\r?\n/).find((line) => line.startsWith('data:'))
  if (!payloadLine) {
    return null
  }

  const payload = payloadLine.slice(5).trim()
  if (!payload) {
    return null
  }

  return JSON.parse(payload) as T
}

function findFrameBoundary(buffer: string) {
  const match = /\r?\n\r?\n/.exec(buffer)
  if (!match) {
    return null
  }
  return { index: match.index, length: match[0].length }
}

async function resolveStreamError(response: Response) {
  try {
    const payload = (await response.json()) as { message?: string }
    return payload.message ?? i18n.t('logs.connectFailed')
  } catch {
    return i18n.t('logs.connectionStatus', { status: response.status })
  }
}

export function streamLogEvents<T extends CompletionEvent>(
  url: string,
  handlers: LogStreamHandlers<T>,
) {
  const controller = new AbortController()

  void (async () => {
    try {
      const token = getAccessToken()
      const response = await fetch(url, {
        method: 'GET',
        headers: token ? { Authorization: `Bearer ${token}` } : undefined,
        signal: controller.signal,
      })

      if (!response.ok) {
        throw new Error(await resolveStreamError(response))
      }
      if (!response.body) {
        throw new Error(i18n.t('logs.unavailable'))
      }

      const reader = response.body.getReader()
      const decoder = new TextDecoder()
      let buffer = ''

      while (true) {
        const { value, done } = await reader.read()
        if (controller.signal.aborted) return
        if (done) {
          break
        }

        buffer += decoder.decode(value, { stream: true })
        while (!controller.signal.aborted) {
          const boundary = findFrameBoundary(buffer)
          if (!boundary) {
            break
          }
          const frame = buffer.slice(0, boundary.index)
          buffer = buffer.slice(boundary.index + boundary.length)
          const event = parseLogEvent<T>(frame)
          if (!event) {
            continue
          }

          handlers.onEvent(event)
          if (event.completed) {
            handlers.onDone?.()
            return
          }
        }
      }

      if (buffer.trim()) {
        const event = parseLogEvent<T>(buffer)
        if (event) {
          handlers.onEvent(event)
        }
      }
      handlers.onDone?.()
    } catch (error) {
      if (
        controller.signal.aborted ||
        (error instanceof DOMException && error.name === 'AbortError')
      ) {
        return
      }
      handlers.onError?.(resolveErrorMessage(error, i18n.t('logs.connectFailed')))
    } finally {
      // 格式错误或回调异常也要断开连接，停止服务端订阅。
      controller.abort()
    }
  })()

  return () => controller.abort()
}

import { act, cleanup, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { useAuthStore } from '../stores/auth'
import { useEventStream } from './useEventStream'

const user = { id: 1, username: 'a', displayName: 'A', role: 'admin' }
const request = vi.fn()
const frame =
  'event: backup_success\r\ndata: {"body":"站点",\r\ndata: "timestamp":"2026-04-01T00:00:00Z"}\r\n\r\n'
function stream(chunks: string[]) {
  const encoder = new TextEncoder()
  const reader = {
    read: async () =>
      chunks.length ? { value: encoder.encode(chunks.shift()), done: false } : { done: true },
  }
  return { status: 200, ok: true, body: { getReader: () => reader } }
}
beforeEach(() => {
  vi.useFakeTimers()
  vi.stubGlobal('fetch', request)
  useAuthStore.getState().applyAuth('session', user)
})
afterEach(() => {
  cleanup()
  useAuthStore.getState().logout()
  vi.useRealTimers()
  vi.resetAllMocks()
  vi.unstubAllGlobals()
})
async function advance(ms = 0) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms)
  })
}
it('reads split CRLF frames, filters events and retries EOF and network failures with backoff', async () => {
  const onEvent = vi.fn()
  const types = Object.freeze(['verify_failed', 'backup_success'])
  request
    .mockResolvedValueOnce(
      stream([
        ': hello\n\ndata: invalid\n\n',
        frame.slice(0, -1),
        '\ndata: {"type":"agent_outdated","timestamp":"2026-04-01T00:00:00Z"}\n\n',
      ]),
    )
    .mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValueOnce({ ok: false, status: 401 })
  const { result } = renderHook(() => useEventStream(onEvent, types))
  await advance()
  expect(result.current).toBe('reconnecting')
  expect(request).toHaveBeenCalledWith(
    '/api/events/stream',
    expect.objectContaining({ headers: { Authorization: 'Bearer session' } }),
  )
  expect(onEvent).toHaveBeenCalledExactlyOnceWith(
    expect.objectContaining({ body: '站点', type: 'backup_success' }),
  )
  await advance(999)
  expect(request).toHaveBeenCalledTimes(1)
  await advance(1)
  expect(request).toHaveBeenCalledTimes(2)
  await advance(1999)
  expect(request).toHaveBeenCalledTimes(2)
  await advance(1)
  expect(result.current).toBe('unavailable')
  await advance(90000)
  expect(request).toHaveBeenCalledTimes(3)
})
it('aborts a previous session and stops retries on unmount', async () => {
  let finish!: (result: ReturnType<typeof stream>) => void
  request
    .mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          finish = resolve
        }),
    )
    .mockResolvedValueOnce(stream([]))
  const onEvent = vi.fn()
  const { unmount } = renderHook(() => useEventStream(onEvent))
  const signal = request.mock.calls[0][1].signal
  act(() => useAuthStore.getState().applyAuth('next', { ...user, id: 2 }))
  expect(signal.aborted).toBe(true)
  finish(stream([frame]))
  await advance()
  expect(request.mock.calls[1][1].headers.Authorization).toBe('Bearer next')
  expect(onEvent).not.toHaveBeenCalled()
  unmount()
  await advance(90000)
  expect(request).toHaveBeenCalledTimes(2)
})

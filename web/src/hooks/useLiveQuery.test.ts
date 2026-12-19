import { act, renderHook, waitFor } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { useLiveQuery } from './useLiveQuery'

it('updates translated failure text without cancelling a request or retrying it', async () => {
  const events = new Set<string>()
  let fail!: () => void
  const load = vi.fn(
    (_query: number, _signal: AbortSignal) =>
      new Promise<string>((_, reject) => {
        fail = () => reject(null)
      }),
  )
  const { result, rerender } = renderHook((fallback) => useLiveQuery(4, load, events, fallback), {
    initialProps: '加载失败',
  })
  rerender('Load failed')
  expect(load).toHaveBeenCalledTimes(1)
  expect(load.mock.calls[0][1].aborted).toBe(false)
  await act(async () => fail())
  expect(result.current.error).toBe('Load failed')
  rerender('加载失败')
  expect(result.current.error).toBe('加载失败')
  expect(load).toHaveBeenCalledTimes(1)

  load.mockResolvedValueOnce('fresh')
  act(() => result.current.refresh())
  await waitFor(() => expect(result.current.result).toBe('fresh'))
  expect(result.current.error).toBe('')
  expect(load).toHaveBeenCalledTimes(2)
})

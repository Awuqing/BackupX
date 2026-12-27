import { act, renderHook, waitFor } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import type { CursorPage } from '../../types/file-recovery'
import { useRecoveryPages } from './useRecoveryPages'

it('keeps the cursor across a failed page and retries that page', async () => {
  const load = vi
    .fn<(cursor: number | undefined, signal: AbortSignal) => Promise<CursorPage<number>>>()
    .mockResolvedValueOnce({ items: [10, 9], nextBeforeId: 9 })
    .mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValueOnce({ items: [8] })
  const { result } = renderHook(() => useRecoveryPages(load))
  await waitFor(() => expect(result.current.hasMore).toBe(true))
  act(() => result.current.loadMore())
  await waitFor(() => expect(result.current.error).toBe('offline'))
  expect(result.current.items).toEqual([10, 9])
  act(() => result.current.loadMore())
  await waitFor(() => expect(result.current.items).toEqual([10, 9, 8]))
  expect(load.mock.calls.map(([before]) => before)).toEqual([undefined, 9, 9])
  expect(result.current.hasMore).toBe(false)
})

it('discards a late response when a task or path changes', async () => {
  let finish!: (value: CursorPage<number>) => void
  const load = vi.fn(
    (_cursor: number | undefined, _signal: AbortSignal) =>
      new Promise<CursorPage<number>>((resolve) => {
        finish = resolve
      }),
  )
  const next = vi.fn(async () => ({ items: [21] }))
  const { result, rerender } = renderHook(
    (query: Parameters<typeof useRecoveryPages<number>>[0]) => useRecoveryPages(query),
    { initialProps: load },
  )
  rerender(next)
  expect(load.mock.calls[0][1].aborted).toBe(true)
  await act(async () => finish({ items: [4] }))
  expect(result.current.items).toEqual([21])
})

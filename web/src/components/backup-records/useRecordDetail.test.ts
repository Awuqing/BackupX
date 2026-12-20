import { act, cleanup, renderHook, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { useRecordDetail } from './useRecordDetail'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

it('cancels an old detail and rejects its late response when the URL changes', async () => {
  type Item = { id: number; status: 'success' }
  let finish: (value: Item) => void = () => {}
  const load = vi.fn((id: number, _signal: AbortSignal) =>
    id === 1
      ? new Promise<Item>((resolve) => {
          finish = resolve
        })
      : Promise.resolve<Item>({ id, status: 'success' }),
  )
  const { result, rerender } = renderHook((id) => useRecordDetail(id, load), { initialProps: 1 })
  rerender(2)
  expect(load.mock.calls[0][1].aborted).toBe(true)
  await waitFor(() => expect(result.current.record?.id).toBe(2))
  await act(async () => finish({ id: 1, status: 'success' }))
  expect(result.current.record?.id).toBe(2)
})

it('waits while hidden, refreshes on return and reports completion once', async () => {
  const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
  const load = vi
    .fn()
    .mockResolvedValueOnce({ id: 7, status: 'running' })
    .mockResolvedValue({ id: 7, status: 'success' })
  const done = vi.fn()
  const { result } = renderHook(() => useRecordDetail(7, load, done, 10))
  await waitFor(() => expect(result.current.record?.status).toBe('running'))
  expect(load).toHaveBeenCalledTimes(1)
  hidden.mockReturnValue(false)
  act(() => {
    document.dispatchEvent(new Event('visibilitychange'))
  })
  await waitFor(() => expect(result.current.record?.status).toBe('success'))
  expect(done).toHaveBeenCalledTimes(1)
  act(() => {
    document.dispatchEvent(new Event('visibilitychange'))
  })
  expect(load).toHaveBeenCalledTimes(2)
})

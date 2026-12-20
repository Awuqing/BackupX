import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { previewSchedule } from '../../services/backup-tasks'
import { setApplicationLanguage } from '../../i18n'
import { SchedulePreview } from './SchedulePreview'

vi.mock('../../services/backup-tasks', () => ({ previewSchedule: vi.fn() }))
afterEach(async () => {
  cleanup()
  vi.useRealTimers()
  vi.resetAllMocks()
  await setApplicationLanguage('zh-CN')
})

it('coalesces typing, cancels obsolete previews and shows the server offset', async () => {
  vi.useFakeTimers()
  vi.mocked(previewSchedule)
    .mockImplementationOnce(() => new Promise(() => {}))
    .mockResolvedValueOnce([{ at: '2026-03-11T07:30:00+08:00', outsideWindow: true }])
  const { rerender } = render(<SchedulePreview expr="" />)
  rerender(<SchedulePreview expr="0 2 * * *" />)
  await act(async () => {
    await vi.advanceTimersByTimeAsync(399)
  })
  expect(previewSchedule).not.toHaveBeenCalled()
  await act(async () => {
    await vi.advanceTimersByTimeAsync(1)
  })
  const signal = vi.mocked(previewSchedule).mock.calls[0][2]
  rerender(<SchedulePreview expr="30 7 * * *" windows="time=01:00-03:00" />)
  expect(signal.aborted).toBe(true)
  await act(async () => {
    await vi.advanceTimersByTimeAsync(400)
  })
  expect(previewSchedule).toHaveBeenLastCalledWith(
    '30 7 * * *',
    'time=01:00-03:00',
    expect.any(AbortSignal),
  )
  fireEvent.click(screen.getByText(/预计触发 2026-03-11 07:30:00 UTC\+08:00/))
  expect(screen.getByText('窗口外，跳过')).toBeVisible()
  await act(() => setApplicationLanguage('en-US'))
  await act(() => vi.advanceTimersByTimeAsync(410).then(() => undefined))
  expect(screen.getByText('Outside window · skipped')).toBeVisible()
  expect(screen.getByText(/Next trigger · 2026-03-11 07:30:00 UTC\+08:00/)).toBeVisible()
  expect(previewSchedule).toHaveBeenCalledTimes(2)
})

import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { RecordDuration, type RecordTiming } from './RecordTimes'

const running: RecordTiming = {
  status: 'running',
  startedAt: '2026-01-01T08:10:00+08:00',
  durationSeconds: 0,
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

it('updates an estimate on refresh and switches to the recorded duration after completion', () => {
  const now = vi.spyOn(Date, 'now').mockReturnValue(Date.parse('2026-01-01T00:11:15Z'))
  const { rerender } = render(<RecordDuration record={running} />)
  expect(screen.getByText('已运行约 1 分 15 秒')).toBeInTheDocument()
  now.mockReturnValue(Date.parse('2026-01-01T00:11:30Z'))
  rerender(<RecordDuration record={running} />)
  expect(screen.getByText('已运行约 1 分 30 秒')).toBeInTheDocument()
  rerender(
    <RecordDuration
      record={{
        ...running,
        status: 'success',
        completedAt: '2026-01-01T00:11:18Z',
        durationSeconds: 78,
      }}
    />,
  )
  expect(screen.getByText('1 分 18 秒')).toBeInTheDocument()
})

it('does not present a misleading duration for invalid dates or a clock behind the server', () => {
  vi.spyOn(Date, 'now').mockReturnValue(Date.parse('2026-01-01T00:09:00Z'))
  const { rerender } = render(<RecordDuration record={running} />)
  expect(screen.getByText('—')).toBeInTheDocument()
  rerender(<RecordDuration record={{ ...running, startedAt: 'bad date' }} />)
  expect(screen.getByText('—')).toBeInTheDocument()
  rerender(
    <RecordDuration record={{ ...running, status: 'failed', completedAt: running.startedAt }} />,
  )
  expect(screen.getByText('0 秒')).toBeInTheDocument()
})

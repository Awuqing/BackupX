import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import type { LogStreamHandlers } from '../../services/log-stream'
import type { BackupLogEvent } from '../../types/backup-records'
import { RecordLogViewer } from './RecordLogViewer'

const line: BackupLogEvent = {
  recordId: 7,
  sequence: 1,
  timestamp: '2026-12-01T11:45:56+08:00',
  level: 'info',
  status: 'running',
  message: 'first',
  completed: false,
}
const running = { id: 7, status: 'running' as const, logContent: 'first', logEvents: [line] }
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

it('merges live progress with the snapshot, then switches to saved logs', async () => {
  const stop = vi.fn()
  const subscribe = vi.fn((_id: number, handlers: LogStreamHandlers<BackupLogEvent>) => {
    handlers.onEvent(line)
    for (const [index, name] of ['primary', 'mirror', 'primary'].entries()) {
      handlers.onEvent({
        ...line,
        sequence: index + 2,
        level: 'progress',
        progress: {
          targetName: name,
          bytesSent: 512,
          totalBytes: 1024,
          percent: index === 2 ? 50 : 25,
          speedBps: 128,
        },
      })
    }
    return stop
  })
  const refresh = vi.fn()
  const { rerender } = render(
    <RecordLogViewer record={running} subscribe={subscribe} refresh={refresh} />,
  )
  expect(await screen.findByText('mirror')).toBeInTheDocument()
  expect(screen.getAllByText('primary')).toHaveLength(1)
  expect(screen.getByText('50.0%')).toBeInTheDocument()
  expect(screen.getByLabelText('执行日志').textContent).toBe('[2026-12-01 03:45:56] [INFO] first')
  act(() => {
    subscribe.mock.calls[0][1].onDone?.()
  })
  expect(refresh).toHaveBeenCalledOnce()
  expect(screen.getByRole('button', { name: '重新连接' })).toBeInTheDocument()
  rerender(
    <RecordLogViewer
      record={{ ...running, status: 'success', logContent: 'archive saved' }}
      subscribe={subscribe}
      refresh={refresh}
    />,
  )
  expect(screen.getByText('archive saved')).toBeInTheDocument()
  expect(screen.queryByText('primary')).toBeNull()
  expect(stop).toHaveBeenCalledOnce()
})

it('combines literal search with warnings and copies only the matching lines', async () => {
  const subscribe = vi.fn()
  const writeText = vi.fn().mockResolvedValue(undefined)
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
  try {
    render(
      <RecordLogViewer
        record={{ ...running, status: 'failed', logContent: 'Db ok\n[WARN] slow\nDB[1] 超时' }}
        subscribe={subscribe}
        refresh={vi.fn()}
      />,
    )
    fireEvent.click(screen.getByRole('checkbox'))
    expect(screen.getByLabelText('执行日志')).not.toHaveTextContent('Db ok')
    fireEvent.change(screen.getByLabelText('搜索日志'), { target: { value: 'db[' } })
    fireEvent.click(screen.getByRole('button', { name: '复制当前结果' }))
    await waitFor(() => expect(writeText).toHaveBeenCalledWith('DB[1] 超时'))
    expect(subscribe).not.toHaveBeenCalled()
  } finally {
    Reflect.deleteProperty(navigator, 'clipboard')
  }
})

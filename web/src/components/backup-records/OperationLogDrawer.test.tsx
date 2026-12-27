import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { MemoryRouter } from 'react-router-dom'
import '../../i18n'
import type { LogStreamHandlers } from '../../services/log-stream'
import type { BackupLogEvent } from '../../types/backup-records'
import { OperationLogDrawer } from './OperationLogDrawer'

const base = {
  id: 9,
  backupRecordId: 4,
  taskId: 1,
  nodeId: 2,
  taskName: 'Site',
  triggeredBy: 'ops',
  status: 'success',
  startedAt: '2026-10-10T09:12:00+08:00',
  completedAt: '2026-10-10T09:13:00+08:00',
  durationSeconds: 60,
  logContent: 'finished',
}
afterEach(cleanup)
it('opens a restore with its actual node, custom directory and UTC times', async () => {
  const load = vi
    .fn()
    .mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValue({
      ...base,
      nodeName: 'Edge',
      targetPath: '/srv/test',
      newDirectoryOnly: true,
      selectedPathCount: 2,
    })
  const subscribe = vi.fn()
  render(
    <MemoryRouter>
      <OperationLogDrawer
        title="test"
        id={9}
        load={load}
        subscribe={subscribe}
        onCancel={vi.fn()}
      />
    </MemoryRouter>,
  )
  fireEvent.click(await screen.findByRole('button', { name: '重试' }))
  expect(await screen.findByText('/srv/test')).toBeInTheDocument()
  expect(screen.getByText('仅写入新目录')).toBeVisible()
  expect(screen.getByText('按需恢复 · 2 个路径')).toBeVisible()
  expect(screen.getByRole('link', { name: '文件恢复' })).toHaveAttribute(
    'href',
    '/restore/files?taskId=1&recordId=4',
  )
  expect(screen.getByText('Edge')).toHaveAttribute('href', '/nodes?nodeId=2')
  expect(screen.getByText('备份记录 #4')).toHaveAttribute('href', '/backup/records?recordId=4')
  expect(screen.getByText('2026-10-10 01:12:00')).toBeInTheDocument()
  expect(subscribe).not.toHaveBeenCalled()
})
it('reloads verification details on completion and refreshes the parent list once', async () => {
  const load = vi
    .fn()
    .mockResolvedValueOnce({ ...base, status: 'running', mode: 'deep', logContent: '' })
    .mockResolvedValue({ ...base, mode: 'deep', summary: 'verified' })
  const stop = vi.fn()
  const subscribe = vi.fn((_id: number, _handlers: LogStreamHandlers<BackupLogEvent>) => stop)
  const done = vi.fn()
  render(
    <MemoryRouter>
      <OperationLogDrawer
        id={9}
        title="test"
        load={load}
        subscribe={subscribe}
        onCancel={vi.fn()}
        onSettled={done}
      />
    </MemoryRouter>,
  )
  await waitFor(() => expect(subscribe).toHaveBeenCalledOnce())
  act(() => {
    subscribe.mock.calls[0][1].onDone?.()
  })
  expect(await screen.findByText('verified')).toBeInTheDocument()
  expect(screen.getByText('深度验证')).toBeInTheDocument()
  expect(screen.getByText('finished')).toBeInTheDocument()
  expect(stop).toHaveBeenCalledOnce()
  expect(done).toHaveBeenCalledOnce()
})

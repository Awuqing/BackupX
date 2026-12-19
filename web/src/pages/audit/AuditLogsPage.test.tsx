import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { listAuditLogs, exportAuditLogs } from '../../services/audit'
import { AuditLogsPage } from './AuditLogsPage'

vi.mock('../../services/audit', () => ({ listAuditLogs: vi.fn(), exportAuditLogs: vi.fn() }))

const row = {
  id: 2,
  userId: 5,
  username: 'Alice',
  category: 'backup_task',
  action: 'update',
  targetType: 'backup_task',
  targetId: '14',
  targetName: 'Site',
  detail: 'Changed',
  clientIp: '192.0.2.1',
  createdAt: '2026-02-01T04:05:06+08:00',
}
function open(search = '') {
  vi.mocked(listAuditLogs).mockResolvedValue({ items: [row], total: 11000 })
  render(
    <MemoryRouter useTransitions={false} initialEntries={['/audit?' + search]}>
      <AuditLogsPage />
    </MemoryRouter>,
  )
}
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

it('applies drafts only on submit and exports the applied scope without pagination', async () => {
  open('category=backup_task&page=2')
  expect(await screen.findByText('Site')).toHaveAttribute('href', '/backup/tasks?taskId=14')
  expect(screen.getByText('2026-01-31 20:05:06')).toBeInTheDocument()
  expect(screen.getByText(/10,000/)).toBeInTheDocument()
  expect(listAuditLogs).toHaveBeenCalledWith(
    expect.objectContaining({ category: 'backup_task', offset: 20 }),
    expect.any(AbortSignal),
  )
  const search = screen.getByPlaceholderText('搜索目标名称或事件详情')
  fireEvent.change(search, { target: { value: ' 100%_ ' } })
  expect(screen.getByText('导出 CSV').closest('button')).toBeDisabled()
  expect(listAuditLogs).toHaveBeenCalledTimes(1)
  fireEvent.click(screen.getByText('查询'))
  await waitFor(() =>
    expect(listAuditLogs).toHaveBeenLastCalledWith(
      expect.objectContaining({ keyword: '100%_', offset: 0 }),
      expect.any(AbortSignal),
    ),
  )
  await waitFor(() => expect(screen.getByText('导出 CSV').closest('button')).toBeEnabled())
  fireEvent.change(screen.getByPlaceholderText('搜索目标名称或事件详情'), {
    target: { value: ' 100%_ ' },
  })
  fireEvent.click(screen.getByText('导出 CSV'))
  expect(exportAuditLogs).toHaveBeenCalledWith({ category: 'backup_task', keyword: '100%_' })
})
it('drills into an exact target or IP and resets every filter', async () => {
  open()
  fireEvent.click(await screen.findByText('备份任务 #14'))
  fireEvent.click(await screen.findByText('192.0.2.1'))
  await waitFor(() =>
    expect(listAuditLogs).toHaveBeenLastCalledWith(
      expect.objectContaining({
        targetType: 'backup_task',
        targetId: '14',
        clientIp: '192.0.2.1',
      }),
      expect.any(AbortSignal),
    ),
  )
  fireEvent.click(screen.getByText('重置筛选'))
  await waitFor(() =>
    expect(listAuditLogs).toHaveBeenLastCalledWith(
      { limit: 20, offset: 0 },
      expect.any(AbortSignal),
    ),
  )
})
it('blocks invalid date links from silently requesting or exporting an unfiltered list', async () => {
  open('from=bogus')
  expect(await screen.findByText(/请检查 UTC/)).toBeInTheDocument()
  expect(listAuditLogs).not.toHaveBeenCalled()
  expect(screen.getByText('导出 CSV').closest('button')).toBeDisabled()
  fireEvent.click(screen.getByText('重置筛选'))
  expect(await screen.findByText('Alice')).toBeInTheDocument()
})

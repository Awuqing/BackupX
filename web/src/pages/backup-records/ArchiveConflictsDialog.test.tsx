import '../../i18n'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import { listArchiveConflicts } from '../../services/backup-records'
import { ArchiveConflictsDialog } from './ArchiveConflictsDialog'

vi.mock('../../services/backup-records', () => ({ listArchiveConflicts: vi.fn() }))
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

function open() {
  const onPage = vi.fn()
  const view = render(
    <MemoryRouter initialEntries={['/backup/records?taskId=3&page=4&conflicts=1']}>
      <ArchiveConflictsDialog taskId={3} page={1} onPage={onPage} />
    </MemoryRouter>,
  )
  return { ...view, onPage }
}

it('opens exact backup and replica scopes without losing the underlying result page', async () => {
  vi.mocked(listArchiveConflicts).mockResolvedValue({
    items: [
      { recordId: 7, targetId: 3, otherId: 11, replica: false, taskId: 3 },
      { recordId: 11, targetId: 3, otherId: 7, replica: true, taskId: 3 },
    ],
    page: 1,
    total: 11,
    pageSize: 10,
  })
  const { onPage, unmount } = open()
  expect(await screen.findByRole('link', { name: '备份 #7' })).toHaveAttribute(
    'href',
    '/backup/records?taskId=3&page=4&recordId=7',
  )
  expect(screen.getByRole('link', { name: '备份 #11 的副本' })).toHaveAttribute(
    'href',
    '/replication/records?backupRecordId=11&destTargetId=3',
  )
  expect(screen.getByText('与 #11 共用路径')).toBeVisible()
  expect(listArchiveConflicts).toHaveBeenCalledWith(
    { page: 1, pageSize: 10, taskId: 3 },
    expect.any(AbortSignal),
  )
  expect(screen.getByRole('button', { name: '上一页' })).toBeDisabled()
  fireEvent.click(screen.getByRole('button', { name: '下一页' }))
  expect(onPage).toHaveBeenCalledWith(2)
  unmount()
  expect(vi.mocked(listArchiveConflicts).mock.calls[0][1].aborted).toBe(true)
})

it('reports failed checks separately from clean results and supports a retry', async () => {
  vi.mocked(listArchiveConflicts)
    .mockRejectedValueOnce(new Error('离线'))
    .mockResolvedValueOnce({ page: 1, pageSize: 10, total: 0, items: [] })
  open()
  expect(await screen.findByRole('alert')).toHaveTextContent('离线')
  expect(screen.queryByText('未发现共用路径。')).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: '重试' }))
  expect(await screen.findByText('未发现共用路径。')).toBeVisible()
})

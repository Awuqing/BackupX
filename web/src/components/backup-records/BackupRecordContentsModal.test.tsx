import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { getBackupRecordContents } from '../../services/backup-records'
import { BackupRecordContentsModal } from './BackupRecordContentsModal'

vi.mock('../../services/backup-records', () => ({
  getBackupRecordContents: vi.fn(async (recordId: number) => ({
    recordId,
    total: 36,
    truncated: true,
    basedOnFull: recordId === 2 ? 1 : undefined,
    entries: Array.from({ length: 31 }, (_, i) => ({
      path: 'docs/file-' + i,
      size: 100,
      isDir: false,
    })),
  })),
}))
afterEach(() => {
  cleanup()
  vi.clearAllMocks()
})
it('keeps the selection across searches, pages and a canceled confirmation', async () => {
  const props = { recordId: 3, visible: true, onClose: vi.fn(), onRestoreSelected: vi.fn() }
  const { rerender } = render(<BackupRecordContentsModal {...props} />)
  fireEvent.click(await screen.findByText('全选本页'))
  expect(screen.getByText('恢复选中 (30)')).toBeInTheDocument()
  const input = screen.getByLabelText('按归档路径搜索')
  fireEvent.change(input, { target: { value: 'FILE-30' } })
  fireEvent.click(screen.getByText('docs/file-30'))
  fireEvent.click(screen.getByRole('button', { name: '恢复选中 (31)' }))
  expect(props.onRestoreSelected).toHaveBeenCalledWith(
    Array.from({ length: 31 }, (_, i) => 'docs/file-' + i),
  )
  rerender(<BackupRecordContentsModal {...props} confirming />)
  rerender(<BackupRecordContentsModal {...props} />)
  expect(screen.getByRole('button', { name: '恢复选中 (31)' })).toBeEnabled()
  expect(getBackupRecordContents).toHaveBeenCalledTimes(1)
  fireEvent.click(screen.getByText('清空选择'))
  expect(screen.getByRole('button', { name: '恢复选中 (0)' })).toBeDisabled()
})
it('labels approximate and truncated lists and gives viewers no selection controls', async () => {
  render(<BackupRecordContentsModal visible recordId={2} onClose={vi.fn()} />)
  await screen.findByText(/旧版差异备份/)
  expect(screen.getByText(/仅展示前 31 项/)).toBeInTheDocument()
  expect(screen.queryByRole('checkbox')).toBeNull()
  expect(screen.queryByText(/恢复选中/)).toBeNull()
})

it('opens the real baseline instead of selecting paths from an approximate differential', async () => {
  const onExplore = vi.fn()
  render(
    <BackupRecordContentsModal
      visible
      recordId={2}
      onClose={vi.fn()}
      onExplore={onExplore}
      onRestoreSelected={vi.fn()}
    />,
  )
  fireEvent.click(await screen.findByRole('button', { name: '查看全量基线 #1' }))
  expect(onExplore).toHaveBeenCalledWith(1)
  expect(screen.queryByRole('checkbox')).toBeNull()
  expect(screen.queryByText(/恢复选中/)).toBeNull()
})

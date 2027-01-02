import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter, useLocation, useNavigate } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { useAuthStore } from '../../stores/auth'
import { startVerifyByRecord } from '../../services/verification-records'
import { deleteBackupRecord } from '../../services/backup-records'
import { DownloadError, saveBackupArchive } from '../../services/backup-download'
import { startRestoreFromBackup } from '../../services/restore-records'
import { startReplication } from '../../services/replication-records'
import { listStorageTargets } from '../../services/storage-targets'
import { BackupRecordLogDrawer } from './BackupRecordLogDrawer'

const source = vi.hoisted(() => ({ local: false, locked: true, status: 'success' }))
vi.mock('../../services/backup-download', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../services/backup-download')>()),
  saveBackupArchive: vi.fn(),
}))
vi.mock('../../services/backup-records', () => ({
  deleteBackupRecord: vi.fn(async () => ({ deleted: true })),
  getBackupRecordContents: async () => ({
    recordId: 4,
    total: 2,
    truncated: false,
    entries: [
      { path: 'docs/index', size: 1 },
      { path: 'docs/data', size: 2 },
    ],
  }),
  streamBackupRecordLogs: vi.fn(),
  getBackupRecord: async () => ({
    id: 4,
    taskId: 1,
    status: source.status,
    taskName: 'CRM',
    hasManifest: true,
    taskType: 'file',
    source: { type: 'file', sourcePaths: ['/srv/orders', '/srv/invoices'] },
    fileName: 'orders.tar',
    locked: source.locked,
    storageTargetId: 1,
    storageTargetName: 'Source',
    storagePath: 'example/orders.tar',
    uploadedTargets: 2,
    failedTargets: 1,
    storageUploadResults: [
      { storageTargetId: 1, storageTargetName: 'Source', status: 'success' },
      { storageTargetId: 2, status: 'success', storagePath: 'archive/orders.tar' },
      { storageTargetId: 4, status: 'failed', storagePath: 'failed/orders.tar' },
    ],
    backupKind: 'differential',
    baseRecordId: 3,
    nodeId: 8,
    nodeLocal: source.local,
    nodeName: 'Edge',
    storageTargetType: 's3',
    checksum: 'c'.repeat(64),
  }),
}))
vi.mock('../../services/replication-records', () => ({
  startReplication: vi.fn(async () => ({ id: 9 })),
}))
vi.mock('../../services/storage-targets', () => ({
  listStorageTargets: vi.fn(async () => [
    { id: 1, name: 'Original', enabled: true },
    { id: 2, name: 'Written', enabled: true },
    { id: 3, name: 'Offline', enabled: false },
    { id: 4, name: 'Retry', enabled: true },
    { id: 5, name: 'Archive', enabled: true },
  ]),
}))
vi.mock('../../services/verification-records', () => ({
  startVerifyByRecord: vi.fn(async () => ({ id: 8 })),
}))
vi.mock('../../services/backup-tasks', () => ({
  getBackupTask: async () => ({ id: 1, type: 'file', updatedAt: '2026-12-18T01:20:00.123456789Z' }),
}))
vi.mock('../../services/restore-records', () => ({
  startRestoreFromBackup: vi.fn(async () => ({ id: 6 })),
}))
vi.mock('../restore-records/RestoreConfirmModal', () => ({
  RestoreConfirmModal: ({
    visible,
    selectedPaths,
    onCancel,
    onConfirm,
  }: {
    visible: boolean
    selectedPaths?: string[]
    onCancel: () => void
    onConfirm: (options: { targetPath?: string }) => void
  }) =>
    visible ? (
      <>
        <button onClick={() => onConfirm(selectedPaths ? { targetPath: '/srv/restore' } : {})}>
          模拟确认
        </button>
        <button onClick={onCancel}>返回清单</button>
        <span>{selectedPaths?.join(',')}</span>
      </>
    ) : null,
}))

function Preview() {
  const { pathname, search } = useLocation()
  const navigate = useNavigate()
  return pathname === '/backup/records' ? (
    <BackupRecordLogDrawer recordId={4} visible onCancel={() => navigate('/backup/records')} />
  ) : (
    <span>{pathname + search}</span>
  )
}

beforeEach(() => {
  source.local = false
  source.locked = true
  source.status = 'success'
  useAuthStore.setState({ user: { id: 1, role: 'operator', username: 'ops', displayName: 'Ops' } })
})
function openDrawer() {
  render(
    <MemoryRouter initialEntries={['/backup/records?recordId=4']}>
      <Preview />
    </MemoryRouter>,
  )
}

afterEach(() => {
  cleanup()
  vi.clearAllMocks()
  useAuthStore.setState({ user: null })
})

it('lets a viewer follow the source backup across operations without write actions', async () => {
  useAuthStore.setState({ user: { id: 2, role: 'viewer', username: 'view', displayName: 'View' } })
  openDrawer()
  await screen.findByText('CRM')
  fireEvent.click(screen.getByText('2 个源路径'))
  expect(screen.getByText('/srv/invoices')).toBeVisible()
  expect(screen.getByText('部分写入 2/3')).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: '查看目标' }))
  expect(screen.getByRole('heading', { name: '存储目标上传结果' })).toHaveFocus()
  expect(screen.getByRole('link', { name: '#4' })).toHaveAttribute(
    'href',
    '/storage-targets?storageTargetId=4',
  )
  expect(screen.getAllByRole('link').map((item) => item.getAttribute('href'))).toEqual(
    expect.arrayContaining([
      '/restore/records?backupRecordId=4',
      '/verify/records?backupRecordId=4',
      '/replication/records?backupRecordId=4',
    ]),
  )
  expect(screen.queryByRole('button', { name: /^恢复$|^验证$|^复制到存储$|^删除$/ })).toBeNull()
})

it('requires explicit confirmation for the selected destination and opens the new copy', async () => {
  openDrawer()
  fireEvent.click(await screen.findByRole('button', { name: '复制到存储' }))
  await screen.findByText('Archive')
  expect(listStorageTargets).toHaveBeenCalledOnce()
  expect(screen.queryByText('Original')).toBeNull()
  expect(screen.queryByText('Written')).toBeNull()
  expect(screen.queryByText('Offline')).toBeNull()
  expect(screen.getByText(/恢复还需要对应的全量基线/)).toBeInTheDocument()
  const start = screen.getByRole('button', { name: '开始复制' })
  expect(start).toBeDisabled()
  fireEvent.click(screen.getByText('Retry'))
  fireEvent.click(screen.getByRole('checkbox', { name: /我已核对目标/ }))
  expect(start).toBeEnabled()
  fireEvent.click(screen.getByText('Archive'))
  expect(start).toBeDisabled()
  expect(startReplication).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('checkbox', { name: /我已核对目标/ }))
  fireEvent.click(start)
  expect(
    await screen.findByText('/replication/records?backupRecordId=4&replicationId=9'),
  ).toBeInTheDocument()
  expect(startReplication).toHaveBeenCalledWith(4, 5)
})

it('keeps the verification detail URL after triggering a check', async () => {
  openDrawer()
  fireEvent.click(await screen.findByRole('button', { name: '验证' }))
  expect(startVerifyByRecord).not.toHaveBeenCalled()
  fireEvent.click(await screen.findByText('深度验证'))
  expect(screen.getByText(/临时目录恢复完整备份链/)).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: '开始验证' }))
  expect(startVerifyByRecord).toHaveBeenCalledExactlyOnceWith(4, 'deep')
  expect(await screen.findByText('/verify/records?verifyId=8')).toBeInTheDocument()
})
it('keeps the restore detail URL after confirmation', async () => {
  openDrawer()
  fireEvent.click(await screen.findByRole('button', { name: '恢复' }))
  fireEvent.click(await screen.findByText('模拟确认'))
  expect(await screen.findByText('/restore/records?restoreId=6')).toBeInTheDocument()
  expect(startRestoreFromBackup).toHaveBeenCalledWith(
    4,
    expect.objectContaining({
      expectedTaskUpdatedAt: '2026-12-18T01:20:00.123456789Z',
    }),
  )
})
it('offers a confirmed cleanup retry but blocks ordinary deletion and archive actions', async () => {
  source.locked = false
  source.status = 'deleting'
  vi.mocked(deleteBackupRecord).mockResolvedValueOnce({ deleted: false, pending: true })
  openDrawer()
  const retry = await screen.findByRole('button', { name: '重试清理' })
  expect(screen.queryByRole('button', { name: '删除' })).toBeNull()
  expect(screen.queryByRole('button', { name: /^(恢复|下载|验证|复制到存储)$/ })).toBeNull()
  fireEvent.click(retry)
  expect(await screen.findByText(/仅重试原计划/)).toBeInTheDocument()
  expect(deleteBackupRecord).not.toHaveBeenCalled()
  const confirm = await screen.findByRole('button', { name: '确认继续' })
  await act(async () => fireEvent.click(confirm))
  expect(deleteBackupRecord).toHaveBeenCalledExactlyOnceWith(4)
})

it('displays the full checksum and blocks deletion while locked', async () => {
  openDrawer()
  expect(await screen.findByText('c'.repeat(64))).toBeInTheDocument()
  expect(screen.getByText('Edge')).toHaveAttribute('href', '/nodes?nodeId=8')
  expect(screen.getByText('备份记录 #3')).toHaveAttribute('href', '/backup/records?recordId=3')
  expect(screen.getByRole('button', { name: '删除' })).toBeDisabled()
})

it('confirms selective restore with a custom location and preserves selection on cancel', async () => {
  source.local = true
  openDrawer()
  expect(await screen.findByRole('link', { name: '文件恢复' })).toHaveAttribute(
    'href',
    '/restore/files?taskId=1&recordId=4',
  )
  fireEvent.click(await screen.findByRole('button', { name: '查看内容' }))
  fireEvent.click(await screen.findByText('docs/data'))
  fireEvent.click(screen.getByRole('button', { name: '恢复选中 (1)' }))
  fireEvent.click(await screen.findByText('返回清单'))
  expect(startRestoreFromBackup).not.toHaveBeenCalled()
  fireEvent.click(await screen.findByRole('button', { name: '恢复选中 (1)' }))
  fireEvent.click(await screen.findByText('模拟确认'))
  expect(await screen.findByText('/restore/records?restoreId=6')).toBeInTheDocument()
  expect(startRestoreFromBackup).toHaveBeenCalledOnce()
  expect(startRestoreFromBackup).toHaveBeenCalledWith(4, {
    expectedTaskUpdatedAt: '2026-12-18T01:20:00.123456789Z',
    selectedPaths: ['docs/data'],
    targetPath: '/srv/restore',
  })
})

it('shows the exact object before deletion and does nothing when canceled', async () => {
  source.locked = false
  openDrawer()
  const button = await screen.findByRole('button', { name: '删除' })
  fireEvent.click(button)
  await screen.findByText('删除备份 #4')
  expect(screen.getAllByText('example/orders.tar').length).toBeGreaterThan(1)
  expect(screen.getByText('archive/orders.tar')).toBeInTheDocument()
  expect(screen.queryByText('failed/orders.tar')).not.toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: '取消' }))
  expect(deleteBackupRecord).not.toHaveBeenCalled()
  fireEvent.click(button)
  const confirm = await screen.findByRole('button', { name: '确认删除' })
  await act(async () => fireEvent.click(confirm))
  expect(deleteBackupRecord).toHaveBeenCalledExactlyOnceWith(4)
})

it('cancels, retries and ignores stale progress after a record is closed', async () => {
  const save = vi.mocked(saveBackupArchive)
  save.mockImplementation(async (_, signal, report) => {
    report({ loaded: 1, total: 4 })
    await new Promise((resolve) => signal.addEventListener('abort', resolve, { once: true }))
    report({ loaded: 4, total: 4 })
    return 'cancelled'
  })
  openDrawer()
  const download = await screen.findByRole('button', { name: '下载' })
  fireEvent.click(download)
  expect(await screen.findByText(/1 B \/ 4 B \(25%\)/)).toBeVisible()
  expect(download).not.toBeVisible()
  const first = save.mock.calls[0]
  await act(async () => fireEvent.click(screen.getByRole('button', { name: '取消下载' })))
  expect(first[1].aborted).toBe(true)
  expect(download).toBeVisible()
  expect(download).toBeEnabled()
  fireEvent.click(download)
  const second = save.mock.calls[1]
  act(() => first[2]({ loaded: 3, total: 4 }))
  expect(screen.queryByText(/75%/)).not.toBeInTheDocument()
  cleanup()
  expect(second[1].aborted).toBe(true)
})

it('only switches to buffering when the user chooses it after a picker failure', async () => {
  const save = vi.mocked(saveBackupArchive)
  save.mockRejectedValueOnce(new DownloadError('picker')).mockResolvedValueOnce('browser')
  openDrawer()
  fireEvent.click(await screen.findByRole('button', { name: '下载' }))
  const fallback = await screen.findByRole('button', { name: '兼容下载' })
  expect(save).toHaveBeenCalledTimes(1)
  await act(async () => fireEvent.click(fallback))
  expect(save.mock.calls[1][3]).toBe(true)
  expect(screen.queryByRole('button', { name: '兼容下载' })).not.toBeInTheDocument()
})

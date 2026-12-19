import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter, useLocation, useNavigate } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { useAuthStore } from '../../stores/auth'
import { startRestoreFromBackup } from '../../services/restore-records'
import { startReplication } from '../../services/replication-records'
import { listStorageTargets } from '../../services/storage-targets'
import { BackupRecordLogDrawer } from './BackupRecordLogDrawer'

const source = vi.hoisted(() => ({ local: false }))
vi.mock('../../services/backup-records', () => ({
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
    status: 'success',
    taskName: 'CRM',
    fileName: 'orders.tar',
    locked: true,
    storageTargetId: 1,
    storageTargetName: 'Source',
    storagePath: 'example/orders.tar',
    storageUploadResults: [
      { storageTargetId: 2, status: 'success' },
      { storageTargetId: 4, status: 'failed' },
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
  startVerifyByRecord: async () => ({ id: 8 }),
}))
vi.mock('../../services/backup-tasks', () => ({
  getBackupTask: async () => ({ id: 1, type: 'file' }),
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
    onConfirm: (target?: string) => void
  }) =>
    visible ? (
      <>
        <button onClick={() => onConfirm(selectedPaths ? '/srv/restore' : undefined)}>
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
  expect(await screen.findByText('/verify/records?verifyId=8')).toBeInTheDocument()
})
it('keeps the restore detail URL after confirmation', async () => {
  openDrawer()
  fireEvent.click(await screen.findByRole('button', { name: '恢复' }))
  fireEvent.click(await screen.findByText('模拟确认'))
  expect(await screen.findByText('/restore/records?restoreId=6')).toBeInTheDocument()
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
  fireEvent.click(await screen.findByRole('button', { name: '查看内容' }))
  fireEvent.click(await screen.findByText('docs/data'))
  fireEvent.click(screen.getByRole('button', { name: '恢复选中 (1)' }))
  fireEvent.click(await screen.findByText('返回清单'))
  expect(startRestoreFromBackup).not.toHaveBeenCalled()
  fireEvent.click(await screen.findByRole('button', { name: '恢复选中 (1)' }))
  fireEvent.click(await screen.findByText('模拟确认'))
  expect(await screen.findByText('/restore/records?restoreId=6')).toBeInTheDocument()
  expect(startRestoreFromBackup).toHaveBeenCalledOnce()
  expect(startRestoreFromBackup).toHaveBeenCalledWith(4, ['docs/data'], '/srv/restore', undefined)
})

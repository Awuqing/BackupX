import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter, useLocation, useNavigate } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { useAuthStore } from '../../stores/auth'
import { BackupRecordLogDrawer } from './BackupRecordLogDrawer'

vi.mock('../../services/backup-records', () => ({
  getBackupRecord: async () => ({
    id: 4,
    taskId: 1,
    status: 'success',
    taskName: 'CRM',
    fileName: 'orders.tar',
    locked: true,
    checksum: 'c'.repeat(64),
  }),
}))
vi.mock('../../services/verification-records', () => ({
  startVerifyByRecord: async () => ({ id: 8 }),
}))
vi.mock('../../services/backup-tasks', () => ({
  getBackupTask: async () => ({ id: 1, type: 'file' }),
}))
vi.mock('../../services/restore-records', () => ({
  startRestoreFromBackup: async () => ({ id: 6 }),
}))
vi.mock('../restore-records/RestoreConfirmModal', () => ({
  RestoreConfirmModal: ({ visible, onConfirm }: { visible: boolean; onConfirm: () => void }) =>
    visible ? <button onClick={onConfirm}>模拟确认</button> : null,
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
  expect(screen.getByRole('button', { name: '删除' })).toBeDisabled()
})

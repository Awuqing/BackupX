import { cleanup, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import { BackupTasksPage } from './BackupTasksPage'

vi.mock('../../services/backup-tasks', () => ({
  listBackupTasks: async () => [
    {
      id: 7,
      name: '订单归档',
      type: 'file',
      enabled: true,
      lastStatus: 'failed',
      verifyEnabled: true,
      verifyCronExpr: '0 4 * * *',
      slaHoursRpo: 0,
      retentionDays: 7,
      maxBackups: 10,
      storageTargetName: 'Archive',
    },
  ],
}))
vi.mock('../../services/nodes', () => ({ listNodes: async () => [] }))
vi.mock('../../services/storage-targets', () => ({
  listStorageTargets: async () => [{ id: 1, name: 'Archive', enabled: true }],
}))
vi.mock('../../components/backup-tasks/BackupTaskFormDrawer', () => ({
  BackupTaskFormDrawer: () => null,
}))

afterEach(cleanup)

it('shows the actual last run and verification even without an RPO target', async () => {
  render(
    <MemoryRouter>
      <BackupTasksPage />
    </MemoryRouter>,
  )
  expect(await screen.findByText('订单归档')).toBeInTheDocument()
  expect(screen.getByText('失败')).toBeInTheDocument()
  expect(screen.getByText('定时验证')).toBeInTheDocument()
})

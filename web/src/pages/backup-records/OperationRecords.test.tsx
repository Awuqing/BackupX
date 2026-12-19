import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import '../../i18n'
import {
  getOperationPage,
  type OperationRecord,
  type OperationKind,
} from '../../services/operation-records'
import { listStorageTargets } from '../../services/storage-targets'
import { listNodes } from '../../services/nodes'
import { getReplicationRecord } from '../../services/replication-records'
import { ReplicationRecordsPage } from '../replication-records/ReplicationRecordsPage'
import { OperationRecords } from './OperationRecords'

vi.mock('../../services/operation-records', () => ({ getOperationPage: vi.fn() }))
vi.mock('../../services/backup-tasks', () => ({ listBackupTasks: async () => [] }))
vi.mock('../../services/storage-targets', () => ({ listStorageTargets: vi.fn() }))
vi.mock('../../services/nodes', () => ({ listNodes: vi.fn() }))
vi.mock('../../services/replication-records', () => ({ getReplicationRecord: vi.fn() }))
const base = {
  id: 8,
  taskId: 2,
  backupRecordId: 77,
  triggeredBy: 'operator',
  status: 'failed' as const,
  durationSeconds: 3,
  startedAt: '2026-05-02T03:00:00+08:00',
  errorMessage: 'disk full',
}
function page(item: OperationRecord) {
  return { items: [item], counts: { failed: 25, success: 3 }, page: 2, total: 25, pageSize: 20 }
}
function CurrentRoute() {
  return <span data-testid="query">{useLocation().search}</span>
}
function open(kind: OperationKind) {
  render(
    <MemoryRouter initialEntries={['/?status=failed&page=2&backupRecordId=77']}>
      <OperationRecords kind={kind}>
        {(id, close) => (id ? <button onClick={close}>关闭 #{id}</button> : null)}
      </OperationRecords>
      <CurrentRoute />
    </MemoryRouter>,
  )
}
beforeEach(() => {
  vi.mocked(listNodes).mockResolvedValue([])
  vi.mocked(listStorageTargets).mockResolvedValue([])
})
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

it('treats node zero as a filter but not the operation kind or page size', async () => {
  vi.mocked(getOperationPage).mockResolvedValue({
    items: [],
    counts: {},
    page: 1,
    pageSize: 10,
    total: 0,
  })
  render(
    <MemoryRouter initialEntries={['/restore/records?nodeId=0&pageSize=10']}>
      <OperationRecords kind="restore">{() => null}</OperationRecords>
      <CurrentRoute />
    </MemoryRouter>,
  )
  fireEvent.click(await screen.findByRole('link', { name: '查看全部' }))
  expect(await screen.findByRole('link', { name: '查看成功的备份' })).toHaveAttribute(
    'href',
    '/backup/records?status=success',
  )
  expect(screen.getByTestId('query')).toBeEmptyDOMElement()
})

it('opens a copy with its source, destination, path and transferred digest and preserves filters', async () => {
  const replica = {
    ...base,
    status: 'success' as const,
    errorMessage: '',
    sourceTargetId: 1,
    sourceTargetName: 'Primary',
    destTargetId: 4,
    destTargetName: 'Cold archive',
    fileSize: 1024,
    checksum: 'd'.repeat(64),
    storagePath: 'archive/records/77/data.tar',
  }
  vi.mocked(getOperationPage).mockResolvedValue(page(replica))
  vi.mocked(getReplicationRecord)
    .mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValueOnce(replica)
  render(
    <MemoryRouter initialEntries={['/?destTargetId=4&page=2']}>
      <ReplicationRecordsPage />
      <CurrentRoute />
    </MemoryRouter>,
  )
  expect(await screen.findByRole('link', { name: 'Cold archive' })).toHaveAttribute(
    'href',
    '/storage-targets?storageTargetId=4',
  )
  fireEvent.click(screen.getByRole('button', { name: '详情' }))
  expect(screen.getByTestId('query')).toHaveTextContent('destTargetId=4&page=2&replicationId=8')
  fireEvent.click(await screen.findByRole('button', { name: '重试' }))
  expect(await screen.findByText(replica.checksum)).toBeInTheDocument()
  expect(screen.getByText(replica.storagePath)).toBeInTheDocument()
  expect(screen.getByRole('link', { name: '同一备份的复制记录' })).toHaveAttribute(
    'href',
    '/replication/records?backupRecordId=77',
  )
  expect(getOperationPage).toHaveBeenCalledTimes(1)
  expect(listNodes).not.toHaveBeenCalled()
})

it('links the restore to its source, node and task and keeps the page when reading the log', async () => {
  vi.mocked(getOperationPage).mockResolvedValue(
    page({ ...base, taskName: '站点', nodeId: 3, nodeName: 'Edge' }),
  )
  open('restore')
  expect(await screen.findByRole('link', { name: '站点' })).toHaveAttribute(
    'href',
    '/backup/tasks?taskId=2',
  )
  expect(screen.getByText('Edge')).toHaveAttribute('href', '/nodes?nodeId=3')
  expect(screen.getByText('备份记录 #77')).toHaveAttribute('href', '/backup/records?recordId=77')
  expect(screen.getByText('2026-05-01 19:00:00')).toBeInTheDocument()
  expect(listStorageTargets).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', { name: '查看日志' }))
  expect(screen.getByTestId('query')).toHaveTextContent('restoreId=8')
  fireEvent.click(screen.getByText('关闭 #8'))
  expect(screen.getByTestId('query')).toHaveTextContent('?status=failed&page=2&backupRecordId=77')
  expect(getOperationPage).toHaveBeenCalledTimes(1)
  const input = screen.getByLabelText('源备份编号')
  fireEvent.change(input, { target: { value: '#91' } })
  fireEvent.click(screen.getByRole('button', { name: '搜索' }))
  await waitFor(() =>
    expect(getOperationPage).toHaveBeenLastCalledWith(
      expect.objectContaining({ kind: 'restore', backupRecordId: 91, status: 'failed', page: 1 }),
      expect.any(AbortSignal),
    ),
  )
})

it('shows the verification mode and retries a failed query without loading extra metadata', async () => {
  vi.mocked(getOperationPage)
    .mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValueOnce(
      page({
        ...base,
        taskName: '归档',
        mode: 'deep',
        nodeId: 0,
        summary: '完整性校验失败',
      }),
    )
  open('verify')
  fireEvent.click(await screen.findByRole('button', { name: '重试' }))
  expect(await screen.findByText('深度验证')).toBeInTheDocument()
  expect(screen.getByText('完整性校验失败')).toBeInTheDocument()
  expect(listStorageTargets).not.toHaveBeenCalled()
  expect(listNodes).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', { name: '查看日志' }))
  expect(screen.getByTestId('query')).toHaveTextContent('verifyId=8')
})

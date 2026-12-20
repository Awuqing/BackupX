import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { useAuthStore } from '../../stores/auth'
import { useEventStore } from '../../stores/events'
import { BackupRecordsPage } from './BackupRecordsPage'
import {
  getBackupRecordPage,
  setBackupRecordLock,
  listArchiveConflicts,
} from '../../services/backup-records'
import { listBackupTasks } from '../../services/backup-tasks'
import type { BackupRecordPage } from '../../types/backup-records'

vi.mock('../../services/backup-records', () => ({
  getBackupRecordPage: vi.fn(),
  listArchiveConflicts: vi.fn(),
  setBackupRecordLock: vi.fn(),
}))
vi.mock('../../services/backup-tasks', () => ({ listBackupTasks: vi.fn() }))
vi.mock('../../services/nodes', () => ({ listNodes: async () => [{ id: 7, name: 'edge-west' }] }))
vi.mock('../../services/storage-targets', () => ({ listStorageTargets: async () => [] }))
vi.mock('../../components/backup-records/BackupRecordLogDrawer', () => ({
  BackupRecordLogDrawer: ({ recordId, onCancel }: { recordId?: number; onCancel: () => void }) =>
    recordId ? <button onClick={onCancel}>关闭记录 {recordId}</button> : null,
}))

function fixture(name = 'site', locked = false): BackupRecordPage {
  return {
    counts: { success: 24, failed: 2 },
    total: 24,
    page: 2,
    pageSize: 20,
    items: [
      {
        taskId: 1,
        id: 5,
        status: 'success',
        taskName: name,
        storageTargetId: 2,
        storageTargetName: 'archive',
        checksum: 'a'.repeat(64),
        fileName: 'site.tar',
        fileSize: 4096,
        storagePath: 'archive/site.tar',
        durationSeconds: 18,
        errorMessage: '',
        startedAt: '2026-12-19T00:01:00Z',
        locked,
        backupKind: 'full',
      },
    ],
  }
}

function openPage() {
  render(
    <MemoryRouter initialEntries={['/backup/records?status=success&page=2&locked=false']}>
      <BackupRecordsPage />
    </MemoryRouter>,
  )
}

beforeEach(() => {
  vi.mocked(getBackupRecordPage).mockResolvedValue(fixture())
  vi.mocked(listBackupTasks).mockResolvedValue([])
  useAuthStore.setState({
    user: { id: 1, role: 'viewer', username: 'viewer', displayName: 'Viewer' },
  })
})
afterEach(() => {
  cleanup()
  useEventStore.getState().clear()
  vi.useRealTimers()
  useAuthStore.setState({ user: null })
  vi.resetAllMocks()
})

it('switches to partial writes without counting duplicates or carrying the previous page', async () => {
  openPage()
  await screen.findByText('site')
  const filtered = fixture('mixed targets')
  filtered.page = 1
  filtered.total = 1
  filtered.counts = { success: 1 }
  vi.mocked(getBackupRecordPage).mockResolvedValue(filtered)
  fireEvent.click(screen.getByRole('button', { name: '部分写入' }))
  await screen.findByText('mixed targets')
  expect(vi.mocked(getBackupRecordPage).mock.lastCall?.[0]).toMatchObject({
    partial: true,
    status: undefined,
    locked: false,
    page: 1,
  })
  expect(screen.getByRole('button', { name: /部分写入\s*1/ })).toHaveAttribute(
    'aria-pressed',
    'true',
  )
  fireEvent.click(screen.getByRole('button', { name: '失败' }))
  await waitFor(() =>
    expect(vi.mocked(getBackupRecordPage).mock.lastCall?.[0]).toMatchObject({
      partial: undefined,
      status: 'failed',
      locked: false,
      page: 1,
    }),
  )
})

it('distinguishes incomplete writes from completed and failed jobs', async () => {
  const page = fixture()
  Object.assign(page.items[0], { uploadedTargets: 2, failedTargets: 1 })
  vi.mocked(getBackupRecordPage).mockResolvedValue(page)
  openPage()
  expect(await screen.findByText('部分写入 2/3')).toBeInTheDocument()
})

it('offers a way out of empty filters and directs a new installation to tasks', async () => {
  vi.mocked(getBackupRecordPage).mockResolvedValue({
    ...fixture(),
    items: [],
    total: 0,
    counts: {},
  })
  render(
    <MemoryRouter initialEntries={['/backup/records?locked=false']}>
      <BackupRecordsPage />
    </MemoryRouter>,
  )
  fireEvent.click(await screen.findByRole('link', { name: '查看全部' }))
  expect(await screen.findByRole('link', { name: '备份任务' })).toHaveAttribute(
    'href',
    '/backup/tasks',
  )
  expect(getBackupRecordPage).toHaveBeenLastCalledWith(
    expect.objectContaining({ locked: undefined }),
    expect.anything(),
  )
})

it('does not imply a full, zero-byte backup before a file is reported', async () => {
  const page = fixture()
  const unfinished = {
    ...page.items[0],
    fileName: '',
    checksum: '',
    fileSize: 0,
    durationSeconds: 0,
  }
  page.items = [
    { ...unfinished, status: 'running' },
    { ...unfinished, status: 'failed', id: 6 },
  ]
  vi.mocked(getBackupRecordPage).mockResolvedValueOnce(page)
  openPage()
  expect(await screen.findByText('等待备份结果')).toBeInTheDocument()
  expect(screen.getByText('暂无文件信息')).toBeInTheDocument()
  expect(screen.queryByText(/全量 · 0 B/)).toBeNull()
})

it('updates the current page after a backup without blanking rows or changing filters', async () => {
  openPage()
  expect(await screen.findByText('site')).toBeInTheDocument()
  vi.useFakeTimers()
  let finish!: (page: BackupRecordPage) => void
  vi.mocked(getBackupRecordPage).mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        finish = resolve
      }),
  )
  await act(async () => {
    useEventStore
      .getState()
      .addEvent({ type: 'backup_success', title: '', body: '', timestamp: 'now' })
    await vi.advanceTimersByTimeAsync(500)
  })
  expect(screen.getByText('site')).toBeInTheDocument()
  const calls = vi.mocked(getBackupRecordPage).mock.calls
  expect(calls).toHaveLength(2)
  expect(calls[1][0]).toEqual(calls[0][0])
  await act(async () => finish(fixture('updated')))
  expect(screen.getByText('updated')).toBeInTheDocument()
})

it('keeps the same result when viewing a log and limits actions for viewers', async () => {
  openPage()
  expect(await screen.findByText('site')).toHaveAttribute('href', '/backup/tasks?taskId=1')
  expect(getBackupRecordPage).toHaveBeenCalledWith(
    expect.objectContaining({ page: 2, status: 'success', locked: false }),
    expect.any(AbortSignal),
  )
  expect(screen.queryByRole('button', { name: '锁定' })).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: '详情' }))
  fireEvent.click(screen.getByText('关闭记录 5'))
  expect(getBackupRecordPage).toHaveBeenCalledTimes(1)
  const tabs = within(screen.getByRole('group', { name: '状态' }))
  expect(tabs.getByRole('button', { name: /全部记录/ })).toHaveTextContent('26')
  fireEvent.click(tabs.getByRole('button', { name: /失败/ }))
  await waitFor(() =>
    expect(getBackupRecordPage).toHaveBeenLastCalledWith(
      expect.objectContaining({ page: 1, status: 'failed' }),
      expect.any(AbortSignal),
    ),
  )
  expect(listBackupTasks).toHaveBeenCalledTimes(1)
})

it('ignores late responses and keeps records visible when filter metadata fails', async () => {
  let finish!: (data: BackupRecordPage) => void
  vi.mocked(getBackupRecordPage).mockReturnValueOnce(
    new Promise((resolve) => {
      finish = resolve
    }),
  )
  vi.mocked(listBackupTasks).mockRejectedValueOnce(new Error('unavailable'))
  openPage()
  expect(await screen.findByText(/部分筛选选项加载失败/)).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: /全部记录/ }))
  await screen.findByText('site')
  expect(vi.mocked(getBackupRecordPage).mock.calls[0][1]?.aborted).toBe(true)
  await act(async () => finish(fixture('stale')))
  expect(screen.queryByText('stale')).toBeNull()
})

it('asks for confirmation before unlocking a protected backup', async () => {
  useAuthStore.setState({ user: { id: 1, role: 'operator', username: 'ops', displayName: 'Ops' } })
  vi.mocked(getBackupRecordPage).mockResolvedValue(fixture('site', true))
  openPage()
  fireEvent.click(await screen.findByRole('button', { name: '解锁' }))
  expect(await screen.findByText(/可能被自动清理/)).toBeInTheDocument()
  expect(setBackupRecordLock).not.toHaveBeenCalled()
})

it('opens the original node scope and clears it without losing the backup status', async () => {
  render(
    <MemoryRouter initialEntries={['/backup/records?nodeId=7&status=success&page=2']}>
      <BackupRecordsPage />
    </MemoryRouter>,
  )
  const scope = await screen.findByRole('button', { name: '移除筛选 执行节点 · edge-west' })
  expect(vi.mocked(getBackupRecordPage).mock.lastCall?.[0]).toMatchObject({
    nodeId: 7,
    status: 'success',
    page: 2,
  })
  fireEvent.click(scope)
  await waitFor(() =>
    expect(vi.mocked(getBackupRecordPage).mock.lastCall?.[0]).toMatchObject({
      nodeId: undefined,
      status: 'success',
      page: 1,
    }),
  )
})

it('keeps the storage role visible and clears just the selected scope', async () => {
  render(
    <MemoryRouter
      initialEntries={['/backup/records?storageTargetId=2&additionalTargetId=3&locked=true&page=2']}
    >
      <BackupRecordsPage />
    </MemoryRouter>,
  )
  const extra = await screen.findByRole('button', { name: '移除筛选 其他直写目标 · #3' })
  expect(screen.getByRole('button', { name: '移除筛选 主存储目标 · #2' })).toBeVisible()
  fireEvent.click(extra)
  await waitFor(() =>
    expect(vi.mocked(getBackupRecordPage).mock.lastCall?.[0]).toMatchObject({
      storageTargetId: 2,
      additionalTargetId: undefined,
      locked: true,
      page: 1,
    }),
  )
  expect(screen.queryByRole('button', { name: /移除筛选 其他直写/ })).not.toBeInTheDocument()
})

it('checks paths on demand without polling the archive scan or resetting the current result page', async () => {
  vi.mocked(listArchiveConflicts).mockResolvedValue({ page: 1, pageSize: 10, total: 0, items: [] })
  openPage()
  await screen.findByText('site')
  expect(listArchiveConflicts).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', { name: '核对归档路径' }))
  expect(await screen.findByText('未发现共用路径。')).toBeVisible()
  expect(listArchiveConflicts).toHaveBeenCalledOnce()
  fireEvent.click(screen.getByRole('button', { name: '关闭' }))
  await waitFor(() => expect(screen.queryByText('归档路径检查')).toBeNull())
  expect(getBackupRecordPage).toHaveBeenCalledOnce()
  expect(vi.mocked(getBackupRecordPage).mock.lastCall?.[0]).toMatchObject({
    page: 2,
    locked: false,
    status: 'success',
  })
})

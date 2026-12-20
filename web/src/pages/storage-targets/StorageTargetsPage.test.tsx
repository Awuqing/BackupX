import { MemoryRouter } from 'react-router-dom'
import { useAuthStore } from '../../stores/auth'
import '../../i18n'
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { StorageTargetsPage } from './StorageTargetsPage'
import {
  getStorageTargetCapacity,
  getStorageTargetUsage,
  listStorageTargets,
} from '../../services/storage-targets'
import type { StorageTargetSummary } from '../../types/storage-targets'

vi.mock('../../services/storage-targets', () => ({
  listStorageTargets: vi.fn(),
  getStorageTargetCapacity: vi.fn(),
  getStorageTargetUsage: vi.fn(),
  createStorageTarget: vi.fn(),
  deleteStorageTarget: vi.fn(),
  getStorageTarget: vi.fn(),
  startGoogleDriveAuth: vi.fn(),
  testSavedStorageTarget: vi.fn(),
  testStorageTarget: vi.fn(),
  toggleStorageTargetStar: vi.fn(),
  updateStorageTarget: vi.fn(),
}))
vi.mock('../../components/storage-targets/StorageTargetFormDrawer', () => ({
  StorageTargetFormDrawer: () => null,
}))

afterEach(() => {
  cleanup()
  useAuthStore.setState({ user: null })
})

function mockTarget(quotaBytes = 0, options: Partial<StorageTargetSummary> = {}) {
  vi.mocked(listStorageTargets).mockResolvedValue([
    {
      id: 1,
      name: 'MinIO',
      type: 's3',
      description: '',
      enabled: true,
      starred: false,
      updatedAt: '2026-10-06',
      lastTestStatus: 'success',
      quotaBytes,
      ...options,
    },
  ])
}

describe('storage usage', () => {
  it('lets viewers inspect linked tasks and records without exposing mutations', async () => {
    useAuthStore.setState({
      user: { id: 4, username: 'reader', displayName: 'Reader', role: 'viewer' },
    })
    mockTarget()
    vi.mocked(getStorageTargetUsage).mockResolvedValue({
      targetId: 1,
      targetName: 'MinIO',
      recordCount: 5,
      totalSize: 100,
    })
    render(
      <MemoryRouter initialEntries={['/storage-targets?storageTargetId=1']}>
        <StorageTargetsPage />
      </MemoryRouter>,
    )
    expect(await screen.findByRole('link', { name: '主存储记录 (5)' })).toHaveAttribute(
      'href',
      '/backup/records?storageTargetId=1',
    )
    expect(screen.getByRole('link', { name: '关联任务' })).toHaveAttribute(
      'href',
      '/backup/tasks?storageTargetId=1',
    )
    expect(screen.getByRole('link', { name: '副本记录' })).toHaveAttribute(
      'href',
      '/replication/records?destTargetId=1',
    )
    expect(
      screen.queryByRole('button', { name: /新建存储目标|测试连接|编辑|更多操作|收藏 MinIO/ }),
    ).not.toBeInTheDocument()
  })

  it('keeps failed capacity requests in the attention view and offers a retry', async () => {
    useAuthStore.setState({
      user: { id: 3, username: 'ops', displayName: 'Ops', role: 'operator' },
    })
    mockTarget()
    vi.mocked(getStorageTargetUsage).mockRejectedValueOnce(new Error('offline'))
    render(
      <MemoryRouter initialEntries={['/storage-targets?view=attention']}>
        <StorageTargetsPage />
      </MemoryRouter>,
    )
    expect(await screen.findByRole('button', { name: '重试容量查询' })).toBeVisible()
    expect(screen.getByRole('button', { name: '测试连接' })).toBeVisible()
  })

  it('shows zero tracked bytes and explains missing physical capacity', async () => {
    mockTarget()
    vi.mocked(getStorageTargetUsage).mockResolvedValue({
      targetId: 1,
      targetName: 'MinIO',
      recordCount: 0,
      totalSize: 0,
    })
    render(
      <MemoryRouter>
        <StorageTargetsPage />
      </MemoryRouter>,
    )
    expect(await screen.findByText('已记录用量 0 B')).toBeInTheDocument()
    expect(screen.getByText(/未获取到存储总容量/)).toBeInTheDocument()
    expect(screen.queryByText(/使用率.*%/)).not.toBeInTheDocument()
  })

  it('labels the configured backup quota without pretending it is disk capacity', async () => {
    mockTarget(1024)
    vi.mocked(getStorageTargetUsage).mockResolvedValue({
      targetId: 1,
      targetName: 'MinIO',
      recordCount: 0,
      totalSize: 512,
    })
    render(
      <MemoryRouter>
        <StorageTargetsPage />
      </MemoryRouter>,
    )
    expect(await screen.findByText('备份配额使用率 50%')).toBeInTheDocument()
    expect(screen.getByText(/不代表存储物理容量/)).toBeInTheDocument()
    expect(screen.queryByText(/0 个记录/)).not.toBeInTheDocument()
  })

  it('uses backend capacity in preference to the backup quota', async () => {
    mockTarget(1024)
    vi.mocked(getStorageTargetUsage).mockResolvedValue({
      targetId: 1,
      targetName: 'MinIO',
      recordCount: 0,
      totalSize: 512,
      diskUsage: { total: 4096, used: 1024, scope: 'minio_cluster' },
    })
    render(
      <MemoryRouter>
        <StorageTargetsPage />
      </MemoryRouter>,
    )
    expect(await screen.findByText('MinIO 集群物理容量使用率 25%')).toBeInTheDocument()
    expect(screen.getByText('备份配额 512 B / 1 KB')).toBeInTheDocument()
    expect(screen.queryByText(/备份配额使用率/)).not.toBeInTheDocument()
  })
  it('keeps the local breakdown when disabled without contacting the backend', async () => {
    mockTarget(0, {
      enabled: false,
      recorded: {
        recordCount: 1,
        primaryBytes: 100,
        additionalCount: 2,
        additionalBytes: 80,
        replicaCount: 1,
        replicaBytes: 20,
        totalSize: 200,
      },
    })
    vi.clearAllMocks()
    render(
      <MemoryRouter>
        <StorageTargetsPage />
      </MemoryRouter>,
    )
    expect(await screen.findByText('已记录用量 200 B')).toBeInTheDocument()
    expect(screen.getByText('主存储 100 B · 其他直写 80 B · 副本 20 B')).toBeVisible()
    expect(screen.getByText('已停用，未查询物理容量')).toBeVisible()
    expect(screen.getByRole('link', { name: '其他直写 (2)' })).toHaveAttribute(
      'href',
      '/backup/records?additionalTargetId=1',
    )
    expect(getStorageTargetCapacity).not.toHaveBeenCalled()
    expect(getStorageTargetUsage).not.toHaveBeenCalled()
  })
  it('shows a failed capacity query without reporting zero capacity', async () => {
    mockTarget()
    vi.mocked(getStorageTargetUsage).mockResolvedValue({
      targetId: 1,
      targetName: 'MinIO',
      recordCount: 0,
      totalSize: 0,
      capacityError: 'MinIO 容量查询失败，请检查监控 Token、访问权限和网络连接。',
    })
    render(
      <MemoryRouter>
        <StorageTargetsPage />
      </MemoryRouter>,
    )
    expect(await screen.findByText(/MinIO 容量查询失败/)).toBeInTheDocument()
    expect(screen.queryByText(/使用率.*%/)).not.toBeInTheDocument()
  })
})

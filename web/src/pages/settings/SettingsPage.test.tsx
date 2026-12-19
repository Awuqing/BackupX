import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { checkUpdate, fetchSystemInfo } from '../../services/system'
import { SettingsPage } from './SettingsPage'

vi.mock('../../services/system', () => ({ fetchSystemInfo: vi.fn(), checkUpdate: vi.fn() }))

const info = {
  version: 'dev',
  mode: 'release',
  startedAt: '2026-12-16T12:00:00+08:00',
  uptimeSeconds: 86403,
  databasePath: '/var/lib/backupx/data.db',
  diskTotal: 1024,
  diskUsed: 1024,
  diskFree: 0,
}

function open() {
  render(
    <MemoryRouter>
      <SettingsPage />
    </MemoryRouter>,
  )
}
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

it('distinguishes a full disk from missing statistics and supports manual refresh', async () => {
  vi.mocked(fetchSystemInfo)
    .mockResolvedValueOnce(info)
    .mockResolvedValueOnce({ ...info, diskUsed: 0, diskTotal: 0 })
  open()
  expect(await screen.findByText('磁盘空间紧张')).toBeInTheDocument()
  expect(screen.getByText('0 B')).toBeInTheDocument()
  expect(screen.getByText('2026-12-16 04:00:00 UTC')).toBeInTheDocument()
  expect(screen.getByText('查看版本落后的节点')).toHaveAttribute('href', '/nodes?view=outdated')
  fireEvent.click(screen.getByText('刷新'))
  expect(await screen.findByText('暂时无法读取该分区的容量。')).toBeInTheDocument()
  expect(screen.queryByText('0 B')).toBeNull()
  expect(checkUpdate).not.toHaveBeenCalled()
})

it('does not describe a local build or failed update check as current', async () => {
  vi.mocked(fetchSystemInfo).mockResolvedValue(info)
  vi.mocked(checkUpdate)
    .mockResolvedValueOnce({
      currentVersion: 'dev',
      latestVersion: 'v2.6.0',
      comparable: false,
      hasUpdate: false,
      releaseUrl: 'https://example.org/backupx/releases/1',
    })
    .mockResolvedValueOnce({
      currentVersion: 'dev',
      latestVersion: '',
      hasUpdate: false,
      error: 'Offline',
    })
  open()
  fireEvent.click(screen.getByText('检查更新'))
  expect(await screen.findByText(/无法自动比较/)).toBeInTheDocument()
  expect(screen.queryByText('查看发行版')).toBeNull()
  fireEvent.click(screen.getByText('检查更新'))
  expect(await screen.findByText('Offline')).toBeInTheDocument()
  expect(screen.queryByText(/无法自动比较|没有更新的发行版/)).toBeNull()
})

it('offers verified repository release links when a later build is available', async () => {
  vi.mocked(fetchSystemInfo).mockResolvedValue(info)
  const url = 'https://github.com/Awuqing/BackupX/releases/tag/v2.6.0'
  vi.mocked(checkUpdate).mockResolvedValue({
    currentVersion: 'v2.5.9',
    latestVersion: 'v2.6.0',
    hasUpdate: true,
    releaseUrl: url,
    downloadUrl: 'javascript:void(0)',
  })
  open()
  fireEvent.click(screen.getByText('检查更新'))
  expect(await screen.findByText('查看发行版')).toHaveAttribute('href', url)
  expect(screen.queryByText('下载当前平台安装包')).toBeNull()
})

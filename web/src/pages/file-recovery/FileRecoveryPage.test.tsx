import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { browseFiles, listFilePoints } from '../../services/file-recovery'
import { startRestoreFromBackup } from '../../services/restore-records'
import { useAuthStore } from '../../stores/auth'
import { entry, point } from '../../test/recovery'
import type { FilePage } from '../../types/file-recovery'
import FileRecoveryPage from './FileRecoveryPage'

vi.mock('../../services/backup-tasks', () => ({
  listBackupTasks: async () => [
    { id: 1, type: 'file', name: 'Portal' },
    { id: 2, type: 'mysql', name: 'Other' },
  ],
  getBackupTask: async () => ({
    id: 1,
    type: 'file',
    name: 'Portal',
    sourcePaths: ['/srv/site'],
    updatedAt: '2026-12-08T10:00:00Z',
  }),
}))
vi.mock('../../services/backup-records', () => ({
  getBackupRecord: async (id: number) => ({
    id,
    taskId: 1,
    taskName: 'Portal',
    status: 'success',
    taskType: 'file',
    source: { type: 'file', sourcePaths: ['/srv/site'] },
    nodeLocal: true,
    nodeId: 0,
    backupKind: 'full',
    fileName: 'site.tar',
  }),
}))
vi.mock('../../services/file-recovery', () => ({ browseFiles: vi.fn(), listFilePoints: vi.fn() }))
vi.mock('../../services/restore-records', () => ({
  startRestoreFromBackup: vi.fn(async () => ({ id: 19 })),
}))

const browse = vi.mocked(browseFiles)
const points = vi.mocked(listFilePoints)
function Location() {
  const { pathname, search } = useLocation()
  return <output data-testid="path">{pathname + search}</output>
}
function open(suffix = '') {
  render(
    <MemoryRouter initialEntries={['/restore/files' + suffix]}>
      <Location />
      <FileRecoveryPage />
    </MemoryRouter>,
  )
}
function page(id: number): FilePage {
  return {
    point: point(id),
    nodeLocal: true,
    sourcePaths: ['/srv/site'],
    directory: entry('', { isDir: true }),
    page: 1,
    pageSize: 20,
    total: 1,
    entries: [entry('site/name-' + id + '.txt')],
  }
}
function setUser(role: string) {
  useAuthStore.setState({ user: { id: 1, username: 'sam', displayName: 'Sam', role } })
}
beforeEach(() => {
  setUser('operator')
  points.mockResolvedValue({ items: [point(4), point(3)] })
  browse.mockImplementation(async (query) => page(query.recordId))
})
afterEach(() => {
  cleanup()
  useAuthStore.setState({ user: null })
  vi.clearAllMocks()
})

it('pins the first restore point on refresh and requires confirmation before changing a selection', async () => {
  open()
  fireEvent.click(await screen.findByRole('checkbox', { name: '选择 site/name-4.txt' }))
  expect(screen.getByTestId('path')).toHaveTextContent('/restore/files?taskId=1&recordId=4')
  points.mockResolvedValue({ items: [point(7), point(4), point(3)] })
  fireEvent.click(screen.getByRole('button', { name: '刷新恢复点' }))
  await screen.findByRole('button', { name: /恢复点 #7/ })
  expect(await screen.findByRole('checkbox', { name: '选择 site/name-4.txt' })).toBeChecked()
  fireEvent.click(screen.getByRole('button', { name: /恢复点 #3/ }))
  fireEvent.click(await screen.findByRole('button', { name: '取消' }))
  expect(screen.getByRole('checkbox', { name: '选择 site/name-4.txt' })).toBeChecked()
  fireEvent.click(screen.getByRole('button', { name: /恢复点 #3/ }))
  fireEvent.click(await screen.findByRole('button', { name: '清空并切换' }))
  expect(await screen.findByRole('checkbox', { name: '选择 site/name-3.txt' })).not.toBeChecked()
  expect(screen.queryByText('恢复选中项')).toBeNull()
  expect(startRestoreFromBackup).not.toHaveBeenCalled()
})

it('submits only the reviewed selection and task revision to an unused directory', async () => {
  open('?taskId=1&recordId=3')
  fireEvent.click(await screen.findByRole('checkbox', { name: '选择 site/name-3.txt' }))
  fireEvent.click(screen.getByText('恢复选中项'))
  expect(await screen.findByRole('checkbox', { name: '仅写入新目录' })).toBeChecked()
  const button = screen.getByRole('button', { name: '开始恢复' })
  expect(button).toBeDisabled()
  fireEvent.change(screen.getByLabelText('恢复目录'), { target: { value: '/srv/review' } })
  expect(screen.getByText('第一项将写入 /srv/review/site/name-3.txt')).toBeVisible()
  fireEvent.click(button)
  fireEvent.click(button)
  await waitFor(() =>
    expect(screen.getByTestId('path')).toHaveTextContent('/restore/records?restoreId=19'),
  )
  expect(startRestoreFromBackup).toHaveBeenCalledOnce()
  expect(startRestoreFromBackup).toHaveBeenCalledWith(3, {
    expectedTaskUpdatedAt: '2026-12-08T10:00:00Z',
    newDirectoryOnly: true,
    selectedPaths: ['site/name-3.txt'],
    targetPath: '/srv/review',
  })
})

it('does not replace a missing point with the latest backup', async () => {
  browse.mockRejectedValue(new Error('expired'))
  open('?taskId=1&recordId=99')
  expect(await screen.findByText('expired')).toBeVisible()
  expect(browse.mock.calls.every(([query]) => query.recordId === 99)).toBe(true)
  expect(screen.queryByRole('checkbox')).toBeNull()
})
it('refuses a malformed deep link without reading file names', async () => {
  open('?taskId=1&recordId=bad')
  expect(await screen.findByText(/链接中的任务或恢复点无效/)).toBeVisible()
  expect(browse).not.toHaveBeenCalled()
})
it.each(['viewer', 'remote'])('keeps the catalog read-only for %s', async (kind) => {
  if (kind === 'viewer') setUser('viewer')
  else browse.mockResolvedValue({ ...page(4), nodeLocal: false })
  open()
  expect(await screen.findByText('name-4.txt')).toBeVisible()
  expect(screen.queryByRole('checkbox')).toBeNull()
  expect(screen.queryByText('恢复选中项')).toBeNull()
  expect(screen.getByRole('button', { name: '查看 site/name-4.txt 的历史' })).toBeEnabled()
})

it('keeps the initial folder for searches and lets the user return to the archive root', async () => {
  browse.mockResolvedValueOnce({ ...page(4), directory: entry('site', { isDir: true }) })
  open('?taskId=1&recordId=4')
  await screen.findByRole('button', { name: 'site' })
  expect(browse.mock.calls[0][0].openSingleRoot).toBe(true)
  fireEvent.change(screen.getByLabelText('在此目录和子目录中查找'), { target: { value: 'name-4' } })
  fireEvent.click(screen.getByRole('button', { name: '搜索' }))
  await waitFor(() => expect(browse).toHaveBeenCalledTimes(2))
  expect(browse.mock.calls[1][0]).toMatchObject({
    directory: 'site',
    keyword: 'name-4',
    openSingleRoot: false,
  })
  fireEvent.click(screen.getByRole('button', { name: '全部文件' }))
  await waitFor(() => expect(browse).toHaveBeenCalledTimes(3))
  expect(browse.mock.calls[2][0]).toMatchObject({
    directory: '',
    keyword: '',
    openSingleRoot: false,
  })
})

it('opens the exact older name without placing the path in the URL and can show its siblings', async () => {
  const path = 'site/a/Config.ini'
  browse
    .mockResolvedValueOnce({
      ...page(4),
      compare: point(3),
      entries: [entry(path, { change: 'removed' })],
    })
    .mockResolvedValue({
      ...page(3),
      directory: entry('site/a', { isDir: true }),
      entries: [entry(path)],
    })
  open('?taskId=1&recordId=4')
  fireEvent.click(await screen.findByRole('button', { name: '查看 #3' }))
  await screen.findByRole('checkbox', { name: '选择 ' + path })
  expect(screen.getByTestId('path').textContent).toBe('/restore/files?taskId=1&recordId=3')
  expect(browse.mock.calls[1][0]).toMatchObject({
    directory: 'site/a',
    keyword: 'Config.ini',
    exactName: true,
    openSingleRoot: false,
  })
  fireEvent.click(screen.getByRole('button', { name: '显示同目录内容' }))
  await waitFor(() => expect(browse).toHaveBeenCalledTimes(3))
  expect(browse.mock.calls[2][0]).toMatchObject({
    directory: 'site/a',
    keyword: '',
    exactName: false,
  })
})

it('shows the visible range and returns keyboard focus to results after a page change', async () => {
  browse.mockImplementation(async (q) => ({
    ...page(4),
    total: 10101,
    page: q.page,
    pageSize: q.pageSize,
  }))
  open('?taskId=1&recordId=4')
  expect(await screen.findByText('第 1–20 项，共 10,101 项')).toBeVisible()
  const paging = screen.getByRole('navigation', { name: '文件分页' })
  const next = paging.querySelector('.arco-pagination-item-next')
  expect(next).toBeTruthy()
  fireEvent.click(next!)
  expect(await screen.findByText('第 21–40 项，共 10,101 项')).toBeVisible()
  expect(screen.getByRole('region', { name: '文件列表' })).toHaveFocus()
})

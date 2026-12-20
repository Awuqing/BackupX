import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { startGoogleDriveAuth, cancelGoogleDriveAuth } from '../../services/storage-targets'
import { listRcloneBackends } from '../../services/rclone'
import { StorageTargetFormDrawer } from './StorageTargetFormDrawer'
import type { StorageTargetDetail, StorageTester } from '../../types/storage-targets'

vi.mock('../../services/storage-targets', () => ({
  startGoogleDriveAuth: vi.fn(),
  cancelGoogleDriveAuth: vi.fn(),
  getStorageTarget: vi.fn(),
}))
vi.mock('../../services/rclone', () => ({ listRcloneBackends: vi.fn(async () => []) }))
afterEach(() => {
  cleanup()
  vi.clearAllMocks()
})

function open(initialValue: StorageTargetDetail | null = null) {
  const props = {
    visible: true,
    loading: false,
    initialValue,
    onCancel: vi.fn(),
    onSubmit: vi.fn(),
    onTest: vi.fn<StorageTester>(async () => ({ success: true, message: '已完成测试' })),
    onDriveSaved: vi.fn(),
    onDriveRefresh: vi.fn(),
  }
  render(<StorageTargetFormDrawer {...props} />)
  return props
}

it('shows a single set of form controls and keeps validation close to the save action', async () => {
  const props = open()
  fireEvent.click(await screen.findByRole('button', { name: '保存' }))
  expect(await screen.findByText('请输入存储目标名称')).toBeVisible()
  expect(props.onSubmit).not.toHaveBeenCalled()
  expect(screen.getAllByRole('button', { name: '取消' })).toHaveLength(1)
})

it('identifies a saved connection test and keeps fractional quota values', async () => {
  const initial = {
    id: 3,
    name: 'Archive',
    type: 'local_disk',
    config: { basePath: '/example' },
    enabled: true,
    starred: true,
    description: '',
    lastTestStatus: 'unknown',
    updatedAt: '2026-12-15T00:00:00.123456789Z',
    quotaBytes: 2 ** 29,
  } satisfies StorageTargetDetail
  const props = open(initial)
  fireEvent.click(await screen.findByRole('button', { name: '测试已保存配置' }))
  expect(await screen.findByText('已完成测试')).toBeVisible()
  expect(props.onTest).toHaveBeenCalledWith(
    expect.objectContaining({ quotaBytes: 2 ** 29 }),
    expect.objectContaining({ targetId: 3, saved: true }),
  )
  fireEvent.change(screen.getByLabelText('基础目录'), { target: { value: '/new' } })
  expect(screen.queryByText('已完成测试')).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: '测试当前修改' }))
  expect(await screen.findByText('已完成测试')).toBeVisible()
  expect(props.onTest).toHaveBeenLastCalledWith(
    expect.objectContaining({ config: { basePath: '/new' }, expectedUpdatedAt: initial.updatedAt }),
    expect.objectContaining({ targetId: 3, saved: false }),
  )
  fireEvent.click(screen.getByRole('button', { name: '保存' }))
  expect(props.onSubmit).toHaveBeenCalledWith(
    expect.objectContaining({ expectedUpdatedAt: initial.updatedAt, config: { basePath: '/new' } }),
    3,
  )
})

it('aborts a stale test and ignores a late response after changing the path', async () => {
  const props = open()
  let complete!: (value: { success: boolean; message: string }) => void
  props.onTest.mockImplementationOnce(
    () =>
      new Promise((resolve) => {
        complete = resolve
      }),
  )
  fireEvent.change(await screen.findByLabelText('名称'), { target: { value: 'local' } })
  const path = screen.getByLabelText('基础目录')
  fireEvent.change(path, { target: { value: '/first' } })
  fireEvent.click(screen.getByRole('button', { name: '测试连接' }))
  const options = props.onTest.mock.calls[0][1]
  expect(options.signal.aborted).toBe(false)
  fireEvent.change(path, { target: { value: '/second' } })
  expect(options.signal.aborted).toBe(true)
  fireEvent.click(screen.getByRole('button', { name: '测试连接' }))
  await screen.findByText('已完成测试')
  await act(async () => complete({ success: true, message: '旧结果' }))
  expect(screen.queryByText('旧结果')).toBeNull()
  expect(screen.getByText('已完成测试')).toBeVisible()
})

function savedWebDAV(): StorageTargetDetail {
  return {
    id: 5,
    name: 'Drive',
    type: 'webdav',
    enabled: true,
    starred: false,
    description: '',
    updatedAt: '2026-12-09T00:00:00Z',
    lastTestStatus: 'success',
    config: { endpoint: 'https://old.invalid', username: '********', password: '********' },
    maskedFields: ['username', 'password'],
  }
}

it('does not display masks as typed credentials or use old passwords for new hosts', async () => {
  const props = open(savedWebDAV())
  const password = await screen.findByLabelText('密码')
  const username = screen.getByLabelText('用户名')
  expect(password).toHaveValue('')
  expect(username).toHaveValue('')
  fireEvent.change(password, { target: { value: 'first password' } })
  fireEvent.change(screen.getByLabelText('WebDAV 地址'), {
    target: { value: 'https://new.invalid' },
  })
  expect(password).toHaveValue('')
  fireEvent.click(screen.getByRole('button', { name: '测试当前修改' }))
  fireEvent.click(screen.getByRole('button', { name: '保存' }))
  expect(props.onTest).not.toHaveBeenCalled()
  expect(props.onSubmit).not.toHaveBeenCalled()
  expect(screen.getByText(/请重新填写用户名、密码$/)).toBeInTheDocument()
  fireEvent.change(username, { target: { value: 'new user' } })
  fireEvent.change(password, { target: { value: ' new password ' } })
  fireEvent.click(screen.getByRole('button', { name: '测试当前修改' }))
  await screen.findByText('已完成测试')
  expect(props.onTest.mock.calls[0][0].config).toMatchObject({
    username: 'new user',
    password: ' new password ',
  })
})

it('shows saved FTP ports and rejects invalid numbers before contacting the server', async () => {
  const props = open({
    ...savedWebDAV(),
    type: 'ftp',
    config: { host: 'host.invalid', port: 2121, username: 'alice', password: 'local' },
  })
  const port = await screen.findByLabelText('端口')
  expect(port).toHaveValue('2121')
  fireEvent.change(port, { target: { value: '-21' } })
  fireEvent.click(screen.getByRole('button', { name: '测试当前修改' }))
  expect(screen.getByText(/FTP 端口必须/)).toBeVisible()
  expect(props.onTest).not.toHaveBeenCalled()
})

it('only sends an explicit null after opting to remove an optional credential', async () => {
  const props = open({
    ...savedWebDAV(),
    type: 's3',
    config: {
      endpoint: 'https://s3.invalid',
      region: 'eu',
      bucket: 'vault',
      accessKeyId: '********',
      secretAccessKey: '********',
      minioMetricsToken: '********',
      minioCapacity: true,
    },
    maskedFields: ['accessKeyId', 'secretAccessKey', 'minioMetricsToken'],
  })
  const action = await screen.findByRole('checkbox', { name: '保存时清除MinIO 监控 Token' })
  const token = screen.getByLabelText('MinIO 监控 Token')
  expect(token).toHaveValue('')
  fireEvent.click(action)
  expect(token).toBeDisabled()
  fireEvent.click(screen.getByRole('button', { name: '保存' }))
  expect(props.onSubmit).toHaveBeenCalledWith(
    expect.objectContaining({
      config: expect.objectContaining({ minioMetricsToken: null, secretAccessKey: '********' }),
    }),
    5,
  )
  fireEvent.click(action)
  expect(token).toBeEnabled()
  expect(screen.getByRole('button', { name: '测试已保存配置' })).toBeEnabled()
})

it('loads dynamic metadata on demand and can retry without losing the current draft', async () => {
  const dynamic = vi.mocked(listRcloneBackends)
  dynamic.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce([
    {
      name: 'sftp',
      description: 'SSH',
      options: [
        { key: 'host', label: 'Host name', required: true, isPassword: false, sensitive: true },
      ],
    },
  ])
  open({ ...savedWebDAV(), type: 'sftp', config: { host: '********' }, maskedFields: ['host'] })
  const retry = await screen.findByRole('button', { name: '重试' })
  const name = screen.getByLabelText('名称')
  fireEvent.change(name, { target: { value: 'Changed draft' } })
  fireEvent.click(retry)
  expect(await screen.findByLabelText('host')).toHaveAttribute('type', 'password')
  expect(screen.getByLabelText('名称')).toHaveValue('Changed draft')
  expect(dynamic).toHaveBeenCalledTimes(2)
})

it('searches option names and help without matching or losing entered values', async () => {
  vi.mocked(listRcloneBackends).mockResolvedValueOnce([
    {
      name: 'sftp',
      description: 'SSH',
      options: [
        { key: 'pass', label: 'Password', required: false, isPassword: true },
        { key: 'port', label: 'TCP', required: false, isPassword: false },
      ],
    },
  ])
  open({ ...savedWebDAV(), type: 'sftp', config: { pass: '********' }, maskedFields: ['pass'] })
  fireEvent.click(await screen.findByRole('button', { name: /高级配置/ }))
  const query = screen.getByLabelText('搜索字段名或说明')
  const configured = screen.getByRole('checkbox', { name: '只看已配置项' })
  fireEvent.click(configured)
  expect(screen.queryByLabelText('port')).toBeNull()
  fireEvent.change(screen.getByLabelText('pass'), { target: { value: 'secret-marker' } })
  fireEvent.change(query, { target: { value: 'secret-marker' } })
  expect(screen.queryByLabelText('pass')).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: '重置筛选' }))
  expect(screen.getByLabelText('pass')).toHaveValue('secret-marker')
  fireEvent.change(query, { target: { value: 'tcp' } })
  expect(screen.getByLabelText('port')).toBeVisible()
  expect(screen.queryByLabelText('pass')).toBeNull()
})

it('requires a new Google grant after a client ID change and retains edits on revocation', async () => {
  const props = open({
    id: 8,
    name: 'drive',
    type: 'google_drive',
    enabled: false,
    starred: false,
    description: '',
    lastTestStatus: 'unknown',
    updatedAt: '2026-02-08T02:00:00Z',
    quotaBytes: 512,
    config: { clientId: '********', clientSecret: '********', refreshToken: '********' },
    maskedFields: ['clientId', 'clientSecret', 'refreshToken'],
  })
  vi.mocked(startGoogleDriveAuth).mockResolvedValueOnce({
    flowId: 'test',
    expiresAt: new Date(Date.now() + 20000).toISOString(),
    authUrl: 'https://accounts.google.com/o/oauth2/auth?state=abc',
  })
  vi.mocked(cancelGoogleDriveAuth).mockResolvedValueOnce({ cancelled: true })
  expect(await screen.findByRole('button', { name: '重新授权 Google Drive' })).toBeVisible()
  fireEvent.change(screen.getByLabelText('Client ID'), { target: { value: 'next' } })
  expect(screen.queryByRole('button', { name: '保存' })).toBeNull()
  expect(screen.queryByRole('button', { name: '测试当前修改' })).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: '继续授权' }))
  expect(startGoogleDriveAuth).not.toHaveBeenCalled()
  fireEvent.change(screen.getByLabelText('Client Secret'), { target: { value: 'temporary' } })
  fireEvent.click(screen.getByRole('button', { name: '继续授权' }))
  expect(await screen.findByRole('link', { name: /打开 Google/ })).toBeVisible()
  expect(startGoogleDriveAuth).toHaveBeenCalledWith(
    expect.objectContaining({
      quotaBytes: 512,
      enabled: false,
      expectedUpdatedAt: '2026-02-08T02:00:00Z',
    }),
    8,
    expect.any(AbortSignal),
  )
  fireEvent.click(screen.getByRole('button', { name: /撤销链接/ }))
  expect(await screen.findByLabelText('Client ID')).toHaveValue('next')
  expect(props.onSubmit).not.toHaveBeenCalled()
})

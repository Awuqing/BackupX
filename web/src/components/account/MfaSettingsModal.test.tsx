import '../../i18n'
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import {
  configureOtp,
  enableTwoFactor,
  listTrustedDevices,
  listWebAuthnCredentials,
  prepareTwoFactor,
  regenerateRecoveryCodes,
  revokeTrustedDevice,
  type TwoFactorSetupResult,
  type UserInfo,
} from '../../services/auth'
import { useAuthStore } from '../../stores/auth'
import { listNotifications } from '../../services/notifications'
import { MfaSettingsModal } from './MfaSettingsModal'
import { AccountControls } from './AccountControls'

vi.mock('../../services/notifications', () => ({ listNotifications: vi.fn() }))
vi.mock('../../services/auth', () => ({
  configureOtp: vi.fn(),
  enableTwoFactor: vi.fn(),
  listTrustedDevices: vi.fn(),
  listWebAuthnCredentials: vi.fn(),
  prepareTwoFactor: vi.fn(),
  regenerateRecoveryCodes: vi.fn(),
  revokeTrustedDevice: vi.fn(),
}))

const account: UserInfo = { id: 1, username: 'demo', displayName: 'Demo', role: 'viewer' }
const setup: TwoFactorSetupResult = {
  secret: 'example secret',
  otpAuthUrl: '',
  qrCodeDataUrl: 'data:image/png;base64,',
  twoFactorEnabled: false,
  twoFactorConfirmed: false,
}
const close = vi.fn()
function Panel() {
  const user = useAuthStore((state) => state.user)
  return user && <MfaSettingsModal user={user} onClose={close} />
}
function open(patch: Partial<UserInfo> = {}) {
  useAuthStore.setState({
    token: 'first-session',
    user: { ...account, ...patch },
    status: 'authenticated',
  })
  render(<Panel />)
}
function enter(label: string, text: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value: text } })
}
function click(text: string | RegExp) {
  fireEvent.click(screen.getByRole('button', { name: text }))
}
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
  vi.unstubAllGlobals()
  useAuthStore.getState().logout()
})

it('requires a code before showing recovery codes and waits for acknowledgement even if clipboard fails', async () => {
  vi.mocked(prepareTwoFactor).mockResolvedValue(setup)
  vi.mocked(enableTwoFactor).mockResolvedValue({
    user: { ...account, twoFactorEnabled: true },
    recoveryCodes: ['sample-1', 'sample-2'],
  })
  open()
  expect(listWebAuthnCredentials).not.toHaveBeenCalled()
  expect(listTrustedDevices).not.toHaveBeenCalled()
  click('生成绑定二维码')
  expect(prepareTwoFactor).not.toHaveBeenCalled()
  enter('当前密码', ' user password ')
  click('生成绑定二维码')
  await screen.findByText('example secret')
  expect(prepareTwoFactor).toHaveBeenCalledWith({ currentPassword: ' user password ' })
  expect(screen.queryByLabelText('当前密码')).toBeNull()
  expect(screen.queryByRole('button', { name: '通行密钥' })).toBeNull()
  enter('6 位动态码', '1234')
  click('启用验证器')
  expect(enableTwoFactor).not.toHaveBeenCalled()
  enter('6 位动态码', '123 456')
  click('启用验证器')
  const area = await screen.findByLabelText('一次性恢复码')
  expect(area).toHaveValue('sample-1\nsample-2')
  expect(enableTwoFactor).toHaveBeenCalledWith({ code: '123456' })
  expect(screen.queryByText('example secret')).toBeNull()
  expect(document.querySelector('.arco-drawer-close-icon')).toBeNull()
  fireEvent.keyDown(document, { key: 'Escape', keyCode: 27 })
  expect(close).not.toHaveBeenCalled()
  click('复制恢复码')
  expect(await screen.findByText(/无法写入剪贴板/)).toBeInTheDocument()
  click('我已保存恢复码')
  expect(close).toHaveBeenCalledOnce()
})

it('asks before replacing codes and drops a late result from a previous session', async () => {
  let finish!: (value: Awaited<ReturnType<typeof regenerateRecoveryCodes>>) => void
  vi.mocked(regenerateRecoveryCodes).mockImplementation(
    () =>
      new Promise((resolve) => {
        finish = resolve
      }),
  )
  open({ twoFactorEnabled: true, twoFactorRecoveryCodesRemaining: 2 })
  enter('当前密码', 'user password')
  enter('6 位动态码', '123456')
  click('重新生成恢复码')
  expect(regenerateRecoveryCodes).not.toHaveBeenCalled()
  click('取消')
  click('重新生成恢复码')
  click('确认操作')
  expect(regenerateRecoveryCodes).toHaveBeenCalledOnce()
  useAuthStore.setState({ token: 'new-session', user: { ...account, id: 3 } })
  finish({ user: account, recoveryCodes: ['stale-secret'] })
  await waitFor(() =>
    expect(document.querySelector('.bx-security')).toHaveAttribute('aria-busy', 'false'),
  )
  expect(useAuthStore.getState().user?.id).toBe(3)
  expect(screen.queryByLabelText('一次性恢复码')).toBeNull()
})

it('cancels a previous tab request, retries only a failed list, and revokes just the selected device', async () => {
  vi.mocked(listWebAuthnCredentials).mockImplementation(() => new Promise(() => {}))
  vi.mocked(listTrustedDevices)
    .mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValueOnce([
      {
        id: 'laptop',
        current: true,
        name: 'Notebook',
        createdAt: '',
        expiresAt: '',
        lastUsedAt: '',
        lastIp: '',
      },
    ])
    .mockResolvedValue([])
  vi.mocked(revokeTrustedDevice).mockResolvedValue({ deleted: true })
  open({ trustedDeviceCount: 1 })
  click('通行密钥')
  const signal = vi.mocked(listWebAuthnCredentials).mock.calls[0][0]
  click(/可信设备/)
  expect(signal?.aborted).toBe(true)
  expect(await screen.findByText('offline')).toBeInTheDocument()
  click('重试')
  expect(await screen.findByText('当前浏览器')).toBeInTheDocument()
  enter('当前密码', 'user password')
  click('移除信任')
  expect(revokeTrustedDevice).not.toHaveBeenCalled()
  click('确认操作')
  await screen.findByText('暂无有效的可信设备。')
  expect(revokeTrustedDevice).toHaveBeenCalledWith('laptop', { currentPassword: 'user password' })
  expect(useAuthStore.getState().user?.trustedDeviceCount).toBe(0)
  expect(screen.getByLabelText('当前密码')).toHaveValue('')
})

it('unmounts visible codes when a different session signs in, even for the same user', async () => {
  const user = { ...account, twoFactorEnabled: true }
  useAuthStore.setState({ token: 'first-session', user, status: 'authenticated' })
  vi.mocked(regenerateRecoveryCodes).mockResolvedValue({ user, recoveryCodes: ['example-only'] })
  render(<AccountControls user={user} />)
  click(/Demo/)
  fireEvent.click(await screen.findByText('多因素认证'))
  enter('当前密码', 'user password')
  enter('6 位动态码', '123456')
  click('重新生成恢复码')
  click('确认操作')
  await screen.findByLabelText('一次性恢复码')
  act(() => useAuthStore.setState({ token: 'next-session' }))
  expect(screen.queryByLabelText('一次性恢复码')).toBeNull()
})

it('keeps the other channel draft while updating the email address', async () => {
  vi.mocked(listNotifications).mockResolvedValue([
    {
      id: 1,
      name: 'mail',
      enabled: true,
      type: 'email',
      loginOtp: true,
      onSuccess: false,
      onFailure: false,
      updatedAt: '',
    },
  ])
  open({ emailOtpEnabled: true, email: 'old@example.org' })
  vi.mocked(configureOtp).mockResolvedValue({
    ...account,
    emailOtpEnabled: true,
    email: 'new@example.org',
  })
  click('邮件与短信')
  enter('当前密码', 'user password')
  enter('邮箱', 'new@example.org')
  enter('手机号', '5550100')
  await screen.findByText(/尚未指定短信验证码/)
  expect(screen.getByRole('button', { name: '启用' })).toBeDisabled()
  click('更新接收地址')
  expect(configureOtp).not.toHaveBeenCalled()
  click('确认操作')
  await waitFor(() => expect(screen.queryByText('更新接收地址')).toBeNull())
  expect(configureOtp).toHaveBeenCalledWith({
    channel: 'email',
    enabled: true,
    currentPassword: 'user password',
    email: 'new@example.org',
  })
  expect(screen.getByLabelText('手机号')).toHaveValue('5550100')
})

it('allows disabling an unavailable sign-in method without changing its recipient', async () => {
  vi.mocked(listNotifications).mockRejectedValue(new Error('offline'))
  open({ smsOtpEnabled: true, phone: '5550100' })
  vi.mocked(configureOtp).mockResolvedValue({ ...account, smsOtpEnabled: false, phone: '5550100' })
  click('邮件与短信')
  await screen.findByText('offline')
  enter('当前密码', 'user password')
  enter('手机号', '5550101')
  click('停用')
  click('确认操作')
  await waitFor(() => expect(screen.queryByRole('button', { name: '停用' })).toBeNull())
  expect(configureOtp).toHaveBeenCalledWith({
    currentPassword: 'user password',
    enabled: false,
    channel: 'sms',
  })
  expect(screen.getByLabelText('手机号')).toHaveValue('5550100')
})

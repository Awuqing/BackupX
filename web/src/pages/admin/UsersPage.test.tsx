import '../../i18n'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import {
  listUsers,
  resetUserTwoFactor,
  revokeUserSessions,
  deleteUser,
  type UserSummary,
} from '../../services/users'
import { useAuthStore } from '../../stores/auth'
import { UsersPage } from './UsersPage'

vi.mock('../../services/users', () => ({
  listUsers: vi.fn(),
  resetUserTwoFactor: vi.fn(),
  revokeUserSessions: vi.fn(),
  deleteUser: vi.fn(),
}))
const admin: UserSummary = {
  id: 1,
  username: 'admin',
  displayName: 'Admin',
  role: 'admin',
  disabled: false,
  email: '',
  phone: '',
  mfaEnabled: true,
  twoFactorEnabled: true,
  twoFactorRecoveryCodesRemaining: 2,
  webAuthnEnabled: false,
  webAuthnCredentialCount: 0,
  trustedDeviceCount: 1,
  emailOtpEnabled: false,
  smsOtpEnabled: false,
  createdAt: '2026-11-18T12:00:00Z',
}
function open(search = '') {
  useAuthStore.setState({ user: admin, token: 'admin-session', status: 'authenticated' })
  vi.mocked(listUsers).mockResolvedValue([
    admin,
    { ...admin, id: 2, username: 'former', disabled: true, mfaEnabled: false },
    { ...admin, id: 3, username: 'staff', role: 'operator', mfaEnabled: false },
  ])
  render(
    <MemoryRouter useTransitions={false} initialEntries={['/admin/users?' + search]}>
      <UsersPage />
    </MemoryRouter>,
  )
}
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
  useAuthStore.getState().logout()
})
it('counts only enabled admins and selects missing factors without disabled accounts', async () => {
  open()
  expect(await screen.findByText('staff')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: /管理员 1 已启用的管理员/ })).toBeInTheDocument()
  fireEvent.click(screen.getByText('未开启 MFA'))
  expect(screen.getByText('staff')).toBeInTheDocument()
  expect(screen.queryByText('admin')).toBeNull()
  expect(screen.queryByText('former')).toBeNull()
  expect(screen.getByText('审计')).toHaveAttribute('href', '/audit?targetType=user&targetId=3')
})
it('prevents deleting the current user and does not reset MFA to sign out', async () => {
  open('userId=1')
  vi.mocked(revokeUserSessions).mockResolvedValue(admin)
  fireEvent.click(await screen.findByRole('button', { name: 'admin 更多操作' }))
  fireEvent.click(await screen.findByText('不能删除当前账号'))
  expect(deleteUser).not.toHaveBeenCalled()
  fireEvent.click(screen.getByText('结束登录'))
  expect(await screen.findByText(/将结束该账号在所有设备上的登录/)).toBeInTheDocument()
  expect(revokeUserSessions).not.toHaveBeenCalled()
  fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: '结束登录' }))
  await waitFor(() => expect(revokeUserSessions).toHaveBeenCalledWith(1))
  expect(resetUserTwoFactor).not.toHaveBeenCalled()
  expect(useAuthStore.getState().token).toBe('')
})
it('locks the current user status while still allowing profile edits', async () => {
  open('userId=1')
  fireEvent.click(await screen.findByRole('button', { name: '编辑' }))
  expect(await screen.findByText('不能停用当前登录账号或修改自身角色。')).toBeInTheDocument()
  expect(screen.getByLabelText('账号状态')).toBeDisabled()
  expect(screen.getByLabelText('显示名称')).toBeEnabled()
})

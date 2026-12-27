import '../../i18n'
import { Message } from '@arco-design/web-react'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { changePassword } from '../../services/auth'
import { useAuthStore } from '../../stores/auth'
import { ChangePasswordModal } from './ChangePasswordModal'

vi.mock('../../services/auth', () => ({ changePassword: vi.fn() }))
function fill(name: string, value: string) {
  fireEvent.change(screen.getByLabelText(name), { target: { value } })
}
function open() {
  useAuthStore.setState({ token: 'old-session' })
  const close = vi.fn()
  // 全局消息独立于弹窗挂载，测试中只核对调用，避免动画在 jsdom 关闭后触发。
  const success = vi.spyOn(Message, 'success').mockReturnValue(vi.fn())
  render(<ChangePasswordModal username="operator" onClose={close} />)
  fill('当前密码', 'current example')
  fill('新密码', '  新密码 example  ')
  fill('确认新密码', '  新密码 example  ')
  return { close, success }
}
function submit() {
  fireEvent.click(screen.getByRole('button', { name: '修改密码' }))
}
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.resetAllMocks()
  useAuthStore.getState().logout()
})

it('keeps invalid inputs local, preserves spaces and signs the original session out after a change', async () => {
  const { close, success } = open()
  fill('新密码', '字'.repeat(25))
  submit()
  expect(screen.getByRole('alert')).toHaveTextContent('72 字节')
  fill('新密码', 'other pass')
  submit()
  expect(screen.getByRole('alert')).toHaveTextContent('不一致')
  expect(changePassword).not.toHaveBeenCalled()
  expect(success).not.toHaveBeenCalled()
  fill('新密码', '  新密码 example  ')
  vi.mocked(changePassword).mockResolvedValue({ changed: true })
  submit()
  await waitFor(() => expect(close).toHaveBeenCalledOnce())
  expect(success).toHaveBeenCalledExactlyOnceWith('密码已修改，请重新登录。')
  expect(changePassword).toHaveBeenCalledWith({
    oldPassword: 'current example',
    newPassword: '  新密码 example  ',
  })
  expect(useAuthStore.getState().token).toBe('')
})

it('keeps the dialog open on rejection and does not sign out a newer login', async () => {
  const { close, success } = open()
  vi.mocked(changePassword).mockRejectedValueOnce({
    isAxiosError: true,
    response: { data: { code: 'AUTH_WRONG_PASSWORD' } },
  })
  submit()
  expect(await within(screen.getByRole('dialog')).findByRole('alert')).toHaveTextContent(
    '当前密码不正确',
  )
  expect(useAuthStore.getState().token).toBe('old-session')
  vi.mocked(changePassword).mockImplementationOnce(async () => {
    useAuthStore.setState({ token: 'other-session' })
    return { changed: true }
  })
  submit()
  await waitFor(() => expect(screen.getByLabelText('当前密码')).toBeEnabled())
  expect(close).not.toHaveBeenCalled()
  expect(success).not.toHaveBeenCalled()
  expect(useAuthStore.getState().token).toBe('other-session')
})

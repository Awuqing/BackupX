import { Message } from '@arco-design/web-react'
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { fetchAuditWebhook, updateAuditWebhook } from '../../services/audit'
import { useAuthStore } from '../../stores/auth'
import { AuditDelivery } from './AuditDelivery'

vi.mock('../../services/audit', () => ({ fetchAuditWebhook: vi.fn(), updateAuditWebhook: vi.fn() }))
const status = {
  enabled: true,
  signed: true,
  encrypted: true,
  unavailable: false,
  revision: 'v1-1.5',
}
function open(role = 'admin') {
  useAuthStore.setState({
    token: 'test',
    user: { id: 1, username: 'user', displayName: 'User', role },
  })
  render(<AuditDelivery />)
  if (role === 'admin') fireEvent.click(screen.getByRole('button', { name: /审计推送/ }))
}
afterEach(() => {
  cleanup()
  useAuthStore.setState({ token: '', user: null })
  vi.restoreAllMocks()
  vi.resetAllMocks()
})
function enter(label: string, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
}
function approve() {
  fireEvent.click(screen.getByText(/我已核对接收地址/))
}
function save() {
  return screen.getByText('保存并启用').closest('button')!
}
it('does not offer settings or request status to an operator', () => {
  open('operator')
  expect(screen.queryByRole('button')).toBeNull()
  expect(fetchAuditWebhook).not.toHaveBeenCalled()
})
it('starts blank and requires renewed consent after editing or switching off signing', async () => {
  vi.mocked(fetchAuditWebhook).mockResolvedValue({ ...status, encrypted: false })
  vi.mocked(updateAuditWebhook).mockResolvedValue(undefined)
  const success = vi.spyOn(Message, 'success').mockReturnValue(vi.fn())
  open()
  expect(await screen.findByText(/旧配置以明文保存/)).toBeInTheDocument()
  expect(screen.getByLabelText('接收地址')).toHaveValue('')
  expect(screen.getByLabelText('签名密钥')).toHaveValue('')
  enter('接收地址', 'https://user:pass@sink.invalid')
  enter('签名密钥', 'fixture')
  approve()
  expect(save()).toBeDisabled()
  enter('接收地址', 'https://sink.invalid')
  expect(save()).toBeDisabled()
  approve()
  expect(save()).toBeEnabled()
  fireEvent.click(screen.getByText(/使用 HMAC/))
  expect(screen.queryByLabelText('签名密钥')).toBeNull()
  expect(save()).toBeDisabled()
  approve()
  fireEvent.click(save())
  await waitFor(() => expect(success).toHaveBeenCalledWith('审计推送配置已更新'))
  expect(updateAuditWebhook).toHaveBeenCalledWith({
    expectedRevision: status.revision,
    mode: 'unsigned',
    url: 'https://sink.invalid',
  })
  expect(screen.queryByLabelText('接收地址')).toBeNull()
})
it('requires explicit confirmation for disable and clears both drafts when switching modes', async () => {
  vi.mocked(fetchAuditWebhook).mockResolvedValue(status)
  vi.mocked(updateAuditWebhook).mockResolvedValue(undefined)
  const success = vi.spyOn(Message, 'success').mockReturnValue(vi.fn())
  open()
  await screen.findByLabelText('接收地址')
  enter('接收地址', 'https://sink.invalid')
  enter('签名密钥', 'fixture')
  approve()
  fireEvent.click(screen.getByText('停用推送'))
  expect(screen.getByText('停用并清空').closest('button')).toBeDisabled()
  fireEvent.click(screen.getByText('替换配置'))
  expect(screen.getByLabelText('接收地址')).toHaveValue('')
  expect(screen.getByLabelText('签名密钥')).toHaveValue('')
  fireEvent.click(screen.getByText('停用推送'))
  fireEvent.click(screen.getByText('我确认停用并清空凭据'))
  fireEvent.click(screen.getByText('停用并清空'))
  await waitFor(() => expect(success).toHaveBeenCalledWith('审计推送配置已更新'))
  expect(updateAuditWebhook).toHaveBeenCalledWith({
    expectedRevision: status.revision,
    mode: 'disabled',
  })
  expect(screen.queryByLabelText('接收地址')).toBeNull()
})
it('blocks failed loads, clears conflicted drafts and fetches a fresh revision', async () => {
  vi.mocked(fetchAuditWebhook)
    .mockRejectedValueOnce(new Error('fixture-url'))
    .mockResolvedValueOnce(status)
    .mockResolvedValueOnce({ ...status, revision: 'v2' })
  vi.mocked(updateAuditWebhook).mockRejectedValueOnce({
    isAxiosError: true,
    response: { status: 409, data: { message: 'fixture-secret' } },
  })
  open()
  await screen.findByText('无法读取审计推送状态')
  expect(save()).toBeDisabled()
  fireEvent.click(screen.getByText('重新加载'))
  await screen.findByLabelText('接收地址')
  enter('接收地址', 'https://sink.invalid')
  enter('签名密钥', 'fixture-secret')
  approve()
  fireEvent.click(save())
  expect(await screen.findByText(/配置已被其他管理员更新/)).toBeInTheDocument()
  expect(updateAuditWebhook).toHaveBeenCalledWith({
    expectedRevision: status.revision,
    mode: 'signed',
    url: 'https://sink.invalid',
    secret: 'fixture-secret',
  })
  expect(document.body.innerHTML).not.toContain('fixture-')
  expect(save()).toBeDisabled()
  fireEvent.click(screen.getByText('重新加载'))
  expect(await screen.findByLabelText('接收地址')).toHaveValue('')
  expect(screen.getByLabelText('签名密钥')).toHaveValue('')
  act(() => useAuthStore.setState({ token: 'other' }))
  expect(screen.queryByLabelText('接收地址')).toBeNull()
  expect(fetchAuditWebhook).toHaveBeenCalledTimes(3)
})

import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { fetchSettings, updateSettings } from '../../services/system'
import { useAuthStore } from '../../stores/auth'
import { AuditRetention } from './AuditRetention'

vi.mock('../../services/system', () => ({ fetchSettings: vi.fn(), updateSettings: vi.fn() }))

function open(role = 'admin') {
  useAuthStore.setState({ user: { id: 1, username: 'user', displayName: 'User', role } })
  render(<AuditRetention />)
  if (role === 'admin') fireEvent.click(screen.getByRole('button', { name: /审计保留策略/ }))
}
afterEach(() => {
  cleanup()
  useAuthStore.setState({ user: null })
  vi.resetAllMocks()
})
it('shows no policy control and makes no settings requests for operators', () => {
  open('operator')
  expect(screen.queryByRole('button')).toBeNull()
  expect(fetchSettings).not.toHaveBeenCalled()
})
it('does not assume an unlimited policy when loading fails, and can retry', async () => {
  vi.mocked(fetchSettings)
    .mockRejectedValueOnce(new Error('offline'))
    .mockResolvedValueOnce({ audit_retention_days: '60' })
  open()
  expect(await screen.findByText('offline')).toBeInTheDocument()
  expect(screen.getByText('保存').closest('button')).toBeDisabled()
  fireEvent.click(screen.getByText('重试'))
  const input = await screen.findByLabelText('审计日志保留天数')
  fireEvent.change(input, { target: { value: '' } })
  expect(screen.getByText('保存').closest('button')).toBeDisabled()
  fireEvent.change(input, { target: { value: '3651' } })
  expect(screen.getByText('保存').closest('button')).toBeDisabled()
  fireEvent.change(input, { target: { value: '90' } })
  expect(screen.getByText('保存').closest('button')).toBeEnabled()
  expect(updateSettings).not.toHaveBeenCalled()
})
it('requires renewed acknowledgment whenever the shorter policy changes', async () => {
  vi.mocked(fetchSettings).mockResolvedValue({})
  vi.mocked(updateSettings).mockResolvedValue({ audit_retention_days: '30' })
  open()
  const input = await screen.findByLabelText('审计日志保留天数')
  fireEvent.change(input, { target: { value: '60' } })
  expect(screen.getByText('保存').closest('button')).toBeDisabled()
  fireEvent.click(screen.getByRole('checkbox'))
  fireEvent.change(input, { target: { value: '30' } })
  expect(screen.getByText('保存').closest('button')).toBeDisabled()
  fireEvent.click(screen.getByRole('checkbox'))
  fireEvent.click(screen.getByText('保存'))
  await waitFor(() => expect(updateSettings).toHaveBeenCalledWith({ audit_retention_days: '30' }))
})

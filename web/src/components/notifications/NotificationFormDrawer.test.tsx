import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import type { NotificationDetail } from '../../types/notifications'
import { NotificationFormDrawer } from './NotificationFormDrawer'

const source: NotificationDetail = {
  id: 4,
  name: 'Ops',
  type: 'webhook',
  enabled: true,
  onFailure: true,
  onSuccess: true,
  eventTypes: ['restore_failed'],
  config: { url: '********', secret: '********' },
  maskedFields: ['url', 'secret'],
  updatedAt: '2026-01-01T00:00:00Z',
}
function open(initialValue: NotificationDetail | null = source) {
  const onSubmit = vi.fn(),
    onTest = vi.fn()
  render(
    <NotificationFormDrawer
      visible
      loading={false}
      testing={false}
      initialValue={initialValue}
      onCancel={vi.fn()}
      onSubmit={onSubmit}
      onTest={onTest}
    />,
  )
  return { onSubmit, onTest }
}
afterEach(cleanup)

it('preserves hidden configuration and explicit events through edits', async () => {
  const { onSubmit } = open()
  expect(screen.getByLabelText('共享密钥')).toHaveValue('')
  expect(screen.getByRole('checkbox', { name: '恢复失败' })).toBeChecked()
  expect(screen.getByRole('checkbox', { name: '备份失败' })).not.toBeChecked()
  fireEvent.click(screen.getByText('验证未通过'))
  fireEvent.click(screen.getByText('保存'))
  await waitFor(() =>
    expect(onSubmit).toHaveBeenCalledWith(
      expect.objectContaining({
        eventTypes: ['restore_failed', 'verify_failed'],
        onFailure: false,
        onSuccess: false,
        config: source.config,
      }),
      4,
    ),
  )
})

it('requires a credential decision when changing the destination', async () => {
  const { onSubmit } = open()
  fireEvent.change(screen.getByLabelText('Webhook 地址'), {
    target: { value: 'https://example.invalid/new' },
  })
  expect(screen.getByText('保存').closest('button')).toBeDisabled()
  fireEvent.click(screen.getByText('清除已保存的共享密钥'))
  fireEvent.click(screen.getByText('保存'))
  await waitFor(() =>
    expect(onSubmit).toHaveBeenCalledWith(
      expect.objectContaining({
        config: { url: 'https://example.invalid/new', secret: null },
      }),
      4,
    ),
  )
})
it('keeps new channel tests behind validation and explicit confirmation', async () => {
  const { onTest } = open(null)
  fireEvent.click(screen.getByText('发送测试'))
  expect(screen.getByText('请输入通知名称')).toBeInTheDocument()
  fireEvent.change(screen.getByLabelText('名称'), { target: { value: 'Ops' } })
  fireEvent.change(screen.getByLabelText('Webhook 地址'), {
    target: { value: 'https://example.invalid/hooks' },
  })
  fireEvent.click(screen.getByText('仅告警'))
  fireEvent.click(screen.getByText('发送测试'))
  expect(await screen.findByText(/当前填写的配置/)).toBeInTheDocument()
  expect(onTest).not.toHaveBeenCalled()
  fireEvent.click(screen.getByText('确认发送'))
  await waitFor(() => expect(onTest).toHaveBeenCalledTimes(1))
})

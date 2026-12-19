import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { alertEvents } from '../../components/notifications/subscriptions'
import {
  createNotification,
  deleteNotification,
  listNotifications,
  testSavedNotification,
} from '../../services/notifications'
import { useAuthStore } from '../../stores/auth'
import { NotificationsPage } from './NotificationsPage'

vi.mock('../../services/notifications', () => ({
  listNotifications: vi.fn(),
  createNotification: vi.fn(),
  deleteNotification: vi.fn(),
  testSavedNotification: vi.fn(),
}))
const item = {
  id: 2,
  name: 'Ops',
  enabled: true,
  onSuccess: true,
  onFailure: false,
  type: 'webhook' as const,
  eventTypes: alertEvents.slice(1),
  updatedAt: '2026-12-18T18:00:00Z',
}
function open(role = 'operator', search = '') {
  useAuthStore.setState({ user: { id: 3, username: 'ops', displayName: 'Ops', role } })
  vi.mocked(listNotifications).mockResolvedValue([
    item,
    { ...item, id: 4, name: 'Disabled', enabled: false, eventTypes: ['backup_failed'] },
  ])
  render(
    <MemoryRouter useTransitions={false} initialEntries={['/settings/notifications?' + search]}>
      <NotificationsPage />
    </MemoryRouter>,
  )
}
afterEach(() => {
  cleanup()
  useAuthStore.setState({ user: null })
  vi.resetAllMocks()
})

it('keeps viewer access read-only and supports a link back to audit history', async () => {
  open('viewer', 'notificationId=2')
  expect(await screen.findByText('Ops')).toBeInTheDocument()
  expect(screen.queryByText('Disabled')).toBeNull()
  expect(screen.getByText('查看审计')).toHaveAttribute(
    'href',
    '/audit?targetType=notification&targetId=2',
  )
  expect(screen.queryByRole('button', { name: /编辑|添加通知|新建渠道|删除|测试/ })).toBeNull()
})

it('prefills a draft only with alerts missing across all enabled channels', async () => {
  open('operator', 'view=disabled')
  fireEvent.click(await screen.findByText('为缺失告警新建渠道'))
  expect(await screen.findByText('已订阅 1 类事件')).toBeInTheDocument()
  expect(screen.getByRole('checkbox', { name: '备份失败' })).toBeChecked()
  expect(screen.getByRole('checkbox', { name: '恢复失败' })).not.toBeChecked()
  expect(createNotification).not.toHaveBeenCalled()
})

it('confirms tests and deletion separately, never sending a message on cancel', async () => {
  open('admin', 'notificationId=2')
  fireEvent.click(await screen.findByText('测试'))
  expect(await screen.findByText(/已保存的接收方/)).toBeInTheDocument()
  fireEvent.click(screen.getByText('取消'))
  expect(testSavedNotification).not.toHaveBeenCalled()
  fireEvent.click(screen.getByText('删除'))
  expect(await screen.findByText(/登录验证码/)).toBeInTheDocument()
  expect(deleteNotification).not.toHaveBeenCalled()
  fireEvent.click(screen.getAllByText('删除')[1])
  await waitFor(() => expect(deleteNotification).toHaveBeenCalledWith(2))
})

import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import { setApplicationLanguage } from '../i18n'
import { useAuthStore } from '../stores/auth'
import { AppLayout } from './AppLayout'

vi.mock('../hooks/useEventStream', () => ({ useEventStream: () => undefined }))

afterEach(async () => {
  cleanup()
  useAuthStore.setState({ user: null })
  await setApplicationLanguage('zh-CN')
})

it('keeps accessible names and current route when collapsed and hides admin links for viewers', () => {
  useAuthStore.setState({
    user: { id: 1, role: 'viewer', username: 'viewer', displayName: '只读用户' },
  })
  render(
    <MemoryRouter initialEntries={['/settings/notifications']}>
      <AppLayout />
    </MemoryRouter>,
  )
  const nav = within(screen.getByRole('navigation', { name: '主导航' }))
  expect(nav.queryByRole('link', { name: '访问管理' })).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: '收起导航' }))
  expect(nav.getByRole('link', { name: '通知配置' })).toHaveAttribute('aria-current', 'page')
  expect(nav.getByRole('link', { name: '系统设置' })).not.toHaveAttribute('aria-current')
  fireEvent.click(nav.getByRole('link', { name: '备份任务' }))
  expect(nav.getByRole('link', { name: '备份任务' })).toHaveAttribute('aria-current', 'page')
})

it('translates the complete navigation for an administrator', async () => {
  useAuthStore.setState({ user: { id: 2, role: 'admin', username: 'admin', displayName: 'Admin' } })
  render(
    <MemoryRouter initialEntries={['/admin/api-keys']}>
      <AppLayout />
    </MemoryRouter>,
  )
  await act(() => setApplicationLanguage('en-US'))
  expect(screen.getByRole('link', { name: 'Access control' })).toHaveAttribute(
    'aria-current',
    'page',
  )
  expect(screen.getByRole('navigation')).not.toHaveTextContent('menu.')
})

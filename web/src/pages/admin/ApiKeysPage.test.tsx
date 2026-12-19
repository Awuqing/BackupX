import '../../i18n'
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import {
  createApiKey,
  listApiKeys,
  revokeApiKey,
  toggleApiKey,
  type ApiKeySummary,
} from '../../services/api-keys'
import { ApiKeysPage } from './ApiKeysPage'

vi.mock('../../services/api-keys', () => ({
  createApiKey: vi.fn(),
  listApiKeys: vi.fn(),
  revokeApiKey: vi.fn(),
  toggleApiKey: vi.fn(),
}))

const key: ApiKeySummary = {
  id: 1,
  name: 'metrics',
  role: 'viewer',
  prefix: 'bax_demo',
  createdBy: 'admin',
  createdAt: '2026-01-01T00:00:00Z',
  disabled: false,
}
function open(search = '') {
  vi.mocked(listApiKeys).mockResolvedValue([
    key,
    { ...key, id: 2, name: 'report', expiresAt: new Date(Date.now() + 3600000).toISOString() },
    { ...key, id: 3, name: 'archived', expiresAt: '2020-12-31T12:00:00Z' },
  ])
  return render(
    <MemoryRouter useTransitions={false} initialEntries={['/admin/api-keys?' + search]}>
      <ApiKeysPage />
    </MemoryRouter>,
  )
}
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

it('keeps a new credential hidden until requested and discards it on confirmation', async () => {
  const plainKey = 'temporary-test-marker'
  vi.mocked(createApiKey).mockResolvedValue({ apiKey: key, plainKey })
  open()
  fireEvent.click(await screen.findByText('生成 API Key'))
  fireEvent.change(await screen.findByLabelText('名称'), { target: { value: ' metrics ' } })
  fireEvent.click(screen.getByText('生成'))
  expect(await screen.findByText('显示密钥')).toBeInTheDocument()
  expect(createApiKey).toHaveBeenCalledWith({ name: 'metrics', role: 'viewer', ttlHours: 720 })
  expect(document.body.innerHTML).not.toContain(plainKey)
  fireEvent.click(screen.getByText('显示密钥'))
  expect(screen.getByLabelText('完整密钥')).toHaveValue(plainKey)
  fireEvent.click(screen.getByText('我已保存'))
  await waitFor(() => expect(document.body.innerHTML).not.toContain(plainKey))
  expect(createApiKey).toHaveBeenCalledOnce()
})

it('scopes expiring access and confirms a pause independently of revocation', async () => {
  open()
  await screen.findByText('report')
  fireEvent.click(screen.getByRole('button', { name: /7 天内到期 1/ }))
  expect(screen.queryByText('metrics')).toBeNull()
  expect(screen.queryByText('archived')).toBeNull()
  expect(screen.getByText('审计')).toHaveAttribute('href', '/audit?targetType=api_key&targetId=2')
  fireEvent.click(screen.getByRole('button', { name: '停用' }))
  expect(toggleApiKey).not.toHaveBeenCalled()
  const dialog = await screen.findByRole('dialog')
  fireEvent.click(within(dialog).getByRole('button', { name: '停用' }))
  await waitFor(() => expect(toggleApiKey).toHaveBeenCalledWith(2, true))
  expect(revokeApiKey).not.toHaveBeenCalled()
})

it('never offers reactivation on expired keys and allows cancelling a revoke', async () => {
  open('keyId=3')
  await screen.findByText('archived')
  expect(screen.queryByRole('button', { name: /^(停用|启用)$/ })).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: '撤销' }))
  fireEvent.click(await screen.findByText('取消'))
  expect(revokeApiKey).not.toHaveBeenCalled()
})

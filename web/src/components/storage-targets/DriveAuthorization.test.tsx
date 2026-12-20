import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { cancelGoogleDriveAuth, getStorageTarget } from '../../services/storage-targets'
import { DriveAuthorization } from './DriveAuthorization'
import { announceDriveTarget, validDriveLink } from './drive-events'

vi.mock('../../services/storage-targets', () => ({
  cancelGoogleDriveAuth: vi.fn(),
  getStorageTarget: vi.fn(),
}))
afterEach(() => {
  cleanup()
  vi.resetAllMocks()
})

function fixture() {
  return {
    link: {
      authUrl: 'https://accounts.google.com/o/oauth2/auth?state=fixture',
      flowId: 'drive-test',
      expiresAt: new Date(Date.now() + 60_000).toISOString(),
    },
    name: 'drive',
    targetId: 6,
    onBack: vi.fn(),
    onSaved: vi.fn(),
    onRefresh: vi.fn(),
  }
}

it('opens a safe explicit link and revokes it before returning to the form', async () => {
  const props = fixture()
  expect(validDriveLink(props.link)).toBe(true)
  for (const authUrl of [
    'https://accounts.google.com.evil.invalid?state=fixture',
    'javascript:bad()',
    'http://accounts.google.com?state=fixture',
    'https://accounts.google.com',
  ]) {
    expect(validDriveLink({ ...props.link, authUrl })).toBe(false)
  }
  vi.mocked(cancelGoogleDriveAuth).mockResolvedValueOnce({ cancelled: true })
  render(<DriveAuthorization {...props} />)
  const link = screen.getByRole('link')
  expect(link).toHaveAttribute('target', '_blank')
  expect(link).toHaveAttribute('rel', 'noopener noreferrer')
  fireEvent.click(screen.getByRole('button', { name: '撤销链接并返回修改' }))
  await waitFor(() => expect(props.onBack).toHaveBeenCalledOnce())
  expect(cancelGoogleDriveAuth).toHaveBeenCalledWith('fixture')
})

it('checks the saved target with the API and ignores unrelated events', async () => {
  const props = fixture()
  const target = {
    id: 6,
    name: 'drive',
    type: 'google_drive',
    description: '',
    config: {},
    enabled: true,
    updatedAt: 'now',
    starred: false,
    lastTestStatus: 'unknown' as const,
  }
  vi.mocked(getStorageTarget).mockResolvedValueOnce(target)
  render(<DriveAuthorization {...props} />)
  announceDriveTarget('another', 6)
  announceDriveTarget(props.link.flowId, 7)
  announceDriveTarget(props.link.flowId, 6)
  await waitFor(() => expect(props.onSaved).toHaveBeenCalledWith(target))
  expect(getStorageTarget).toHaveBeenCalledTimes(1)
  expect(getStorageTarget).toHaveBeenCalledWith(6)
})

it('offers a manual refresh when the target cannot be confirmed', async () => {
  const props = fixture()
  vi.mocked(getStorageTarget).mockResolvedValueOnce({
    id: 6,
    name: 'foreign',
    type: 'google_drive',
    description: '',
    config: {},
    enabled: true,
    updatedAt: 'now',
    starred: false,
    lastTestStatus: 'unknown',
  })
  render(<DriveAuthorization {...props} />)
  announceDriveTarget(props.link.flowId, 6)
  expect(await screen.findByText(/无法确认刚保存的目标/)).toBeVisible()
  expect(props.onSaved).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', { name: '关闭并刷新存储列表' }))
  expect(props.onRefresh).toHaveBeenCalledOnce()
})

it('removes expired links without disabling return to edit', async () => {
  const props = fixture()
  props.link.expiresAt = '2001-01-01T00:00:00Z'
  render(<DriveAuthorization {...props} />)
  fireEvent.click(await screen.findByRole('button', { name: '返回修改' }))
  expect(screen.queryByRole('link')).toBeNull()
  expect(cancelGoogleDriveAuth).not.toHaveBeenCalled()
  expect(props.onBack).toHaveBeenCalledOnce()
})

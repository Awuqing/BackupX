import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { StrictMode } from 'react'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import { RouterView } from '../../router'
import { useAuthStore } from '../../stores/auth'
import { completeGoogleDriveAuth } from '../../services/storage-targets'
import { GoogleDriveCallbackPage } from './GoogleDriveCallbackPage'

vi.mock('../../services/storage-targets', () => ({ completeGoogleDriveAuth: vi.fn() }))

afterEach(() => {
  cleanup()
  vi.resetAllMocks()
  useAuthStore.setState({ status: 'anonymous' })
})

function Location() {
  const { pathname, search, hash } = useLocation()
  return <output data-testid="address">{pathname + search + hash}</output>
}

const path = '/storage-targets/google-drive/callback'
function open(query: string, signedIn = true) {
  useAuthStore.setState({ status: signedIn ? 'authenticated' : 'anonymous' })
  return render(
    <StrictMode>
      <MemoryRouter initialEntries={[path + query]}>
        <Location />
        <Routes>
          <Route path={path} element={<GoogleDriveCallbackPage />} />
          <Route path="*" element={null} />
        </Routes>
      </MemoryRouter>
    </StrictMode>,
  )
}

it('submits once per authorization, clears the URL and links to the saved target', async () => {
  for (const id of [2, 3]) {
    vi.mocked(completeGoogleDriveAuth).mockResolvedValueOnce({
      id,
      name: 'Drive ' + id,
      type: 'google_drive',
      flowId: 'fixture',
      enabled: true,
      description: '',
      config: {},
      lastTestStatus: 'unknown',
      starred: false,
      updatedAt: 'now',
    })
    const page = open(`?state=state-${id}&code=c%2B${id}&other=private#ignored`)
    const link = await screen.findByRole('button', { name: '查看存储目标' })
    expect(screen.getByText(new RegExp('Drive ' + id))).toBeVisible()
    expect(screen.getByTestId('address').textContent).toBe(path)
    expect(completeGoogleDriveAuth).toHaveBeenLastCalledWith('state-' + id, 'c+' + id)
    fireEvent.click(link)
    await waitFor(() =>
      expect(screen.getByTestId('address').textContent).toBe(
        '/storage-targets?storageTargetId=' + id,
      ),
    )
    page.unmount()
  }
  expect(completeGoogleDriveAuth).toHaveBeenCalledTimes(2)
})

it.each([
  ['?error=private&code=any&state=a', true, 'Google 未完成授权'],
  ['?code=x&state=a&state=b', true, '回调参数不完整'],
  ['', true, '回调参数不完整'],
  ['?state=test&code=x', false, '请使用发起授权的账号登录'],
] as const)('does not submit %s when invalid or signed out', async (query, auth, text) => {
  open(query, auth)
  expect(await screen.findByText(new RegExp(text))).toBeVisible()
  expect(screen.getByTestId('address').textContent).toBe(path)
  expect(screen.queryByText(/private/)).toBeNull()
  expect(completeGoogleDriveAuth).not.toHaveBeenCalled()
})

it('explains a conflict without echoing untrusted messages', async () => {
  vi.mocked(completeGoogleDriveAuth).mockRejectedValueOnce({
    isAxiosError: true,
    response: { status: 409, data: { message: 'private' } },
  })
  open('?code=a&state=b')
  expect(await screen.findByText(/目标已被修改/)).toBeVisible()
  expect(screen.queryByText(/private/)).toBeNull()
})

it('shows a signed-out callback without copying the code to login navigation state', async () => {
  useAuthStore.setState({ status: 'anonymous', bootstrapped: true })
  render(
    <MemoryRouter initialEntries={[path + '?state=x&code=private']}>
      <Location />
      <RouterView />
    </MemoryRouter>,
  )
  expect(await screen.findByText(/请使用发起授权的账号登录/)).toBeVisible()
  await waitFor(() => expect(screen.getByTestId('address').textContent).toBe(path))
  expect(completeGoogleDriveAuth).not.toHaveBeenCalled()
})

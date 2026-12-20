import { beforeEach, expect, it, vi } from 'vitest'
import {
  completeGoogleDriveAuth,
  cancelGoogleDriveAuth,
  startGoogleDriveAuth,
  createStorageTarget,
  testStorageTarget,
  updateStorageTarget,
} from './storage-targets'

const api = vi.hoisted(() => ({ post: vi.fn(), put: vi.fn() }))
vi.mock('./http', () => ({ http: api }))

beforeEach(() => {
  vi.resetAllMocks()
  api.post.mockResolvedValue({ data: { data: { success: true } } })
  api.put.mockResolvedValue({ data: { data: { id: 5 } } })
})

it('marks typed passwords only on form requests and keeps the selected test scope', async () => {
  const value = {
    type: 'webdav',
    name: 'Archive',
    enabled: true,
    description: '',
    config: { password: ' test pass ' },
    expectedUpdatedAt: '2026-12-18T00:00:00.012345678Z',
  }
  const expected = { ...value, passwordFormat: 'plain' }
  const signal = new AbortController().signal
  await createStorageTarget(value)
  expect(api.post).toHaveBeenLastCalledWith('/storage-targets', expected)
  await updateStorageTarget(5, value)
  expect(api.put).toHaveBeenCalledWith('/storage-targets/5', expected)
  await testStorageTarget(value, { saved: false, signal })
  expect(api.post).toHaveBeenLastCalledWith('/storage-targets/test', expected, {
    timeout: 30000,
    signal,
  })
  await testStorageTarget(value, { targetId: 5, saved: false, signal })
  expect(api.post).toHaveBeenLastCalledWith('/storage-targets/5/test-draft', expected, {
    timeout: 30000,
    signal,
  })
  await testStorageTarget(value, { targetId: 5, saved: true, signal })
  expect(api.post).toHaveBeenLastCalledWith('/storage-targets/5/test', undefined, {
    timeout: 30000,
    signal,
  })
  expect(value).not.toHaveProperty('passwordFormat')
})

it('keeps authorization codes and state out of request URLs', async () => {
  await completeGoogleDriveAuth('one-use-state', 'single-use-code')
  expect(api.post).toHaveBeenCalledWith(
    '/storage-targets/google-drive/complete',
    { state: 'one-use-state', code: 'single-use-code' },
    { timeout: 30000 },
  )
})

it('binds a new authorization to the submitted draft and cancels by POST', async () => {
  const draft = {
    name: 'Drive',
    type: 'google_drive',
    enabled: false,
    quotaBytes: 2048,
    description: '',
    expectedUpdatedAt: '2026-01-01T01:02:03Z',
    config: { folderId: '' },
  }
  const signal = new AbortController().signal
  await startGoogleDriveAuth(draft, 4, signal)
  expect(api.post).toHaveBeenCalledWith(
    '/storage-targets/google-drive/auth-url',
    { ...draft, targetId: 4 },
    { signal },
  )
  await cancelGoogleDriveAuth('single-use')
  expect(api.post).toHaveBeenLastCalledWith('/storage-targets/google-drive/cancel', {
    state: 'single-use',
  })
})

import { afterEach, expect, it, vi } from 'vitest'
import { fetchProfile, type UserInfo } from '../services/auth'
import { useAuthStore } from './auth'
import { useEventStore } from './events'

vi.mock('../services/auth', () => ({ fetchProfile: vi.fn() }))
const admin: UserInfo = { id: 1, username: 'admin', displayName: 'A', role: 'admin' }
const viewer: UserInfo = { id: 2, username: 'viewer', displayName: 'B', role: 'viewer' }
const auth = useAuthStore.getState
const feed = useEventStore.getState
const event = { type: 'backup_success', title: 'site', body: '', timestamp: '2026-04-01T00:00:00Z' }
afterEach(() => {
  auth().logout()
  vi.resetAllMocks()
})

it('counts only unread events kept in the session history', () => {
  for (let i = 0; i < 55; i++) feed().addEvent(event)
  expect(feed().events).toHaveLength(50)
  expect(feed().unreadCount).toBe(50)
  feed().markAllRead()
  feed().addEvent(event)
  expect(feed().unreadCount).toBe(1)
})

it('drops event history when replacing or ending the session', () => {
  auth().applyAuth('first', admin)
  feed().addEvent(event)
  auth().applyAuth('second', viewer)
  expect(feed().events).toEqual([])
  feed().addEvent(event)
  auth().logout()
  expect(feed().unreadCount).toBe(0)
  expect(feed().events).toEqual([])
})

it.each(['success', 'error'])(
  'ignores a late profile %s after switching sessions',
  async (outcome) => {
    auth().applyAuth('first', admin)
    if (outcome === 'success') vi.mocked(fetchProfile).mockResolvedValueOnce(admin)
    else vi.mocked(fetchProfile).mockRejectedValueOnce(new Error('stale session'))
    const pending = auth().bootstrap()
    auth().applyAuth('second', viewer)
    feed().addEvent(event)
    await pending
    expect(auth().user).toEqual(viewer)
    expect(auth().token).toBe('second')
    expect(feed().unreadCount).toBe(1)
  },
)

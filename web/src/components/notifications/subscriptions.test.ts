import { expect, it } from 'vitest'
import type { NotificationDetail } from '../../types/notifications'
import {
  deliveryRules,
  needsCredential,
  notificationDraft,
  subscriptions,
  uncoveredAlerts,
} from './subscriptions'

const source: NotificationDetail = {
  id: 2,
  name: 'Webhook',
  type: 'webhook',
  enabled: true,
  onSuccess: true,
  onFailure: true,
  eventTypes: ['verify_failed', 'storage_unhealthy'],
  config: { url: '********', secret: '********' },
  maskedFields: ['url', 'secret'],
  updatedAt: '2026-12-18T18:00:00Z',
}

it('keeps explicit subscriptions ahead of legacy booleans, including unknown future events', () => {
  expect(subscriptions({ ...source, eventTypes: null })).toEqual([
    'backup_failed',
    'backup_success',
  ])
  const events = ['restore_failed', 'custom']
  expect(notificationDraft({ ...source, eventTypes: events })).toMatchObject({
    eventTypes: events,
    onSuccess: false,
    onFailure: false,
  })
  expect(deliveryRules([])).toEqual({ eventTypes: [], onSuccess: false, onFailure: false })
  expect(notificationDraft(null)).toMatchObject({
    type: 'webhook',
    onFailure: true,
    eventTypes: ['backup_failed'],
  })
})

it('counts only enabled channels when checking alert coverage', () => {
  const missing = uncoveredAlerts([source, { ...source, enabled: false, eventTypes: null }])
  expect(missing).toContain('backup_failed')
  expect(missing).not.toContain('verify_failed')
  expect(missing).not.toContain('storage_unhealthy')
  expect(missing).not.toContain('backup_success')
})

it('requires an explicit credential decision on endpoint changes', () => {
  const draft = notificationDraft(source)
  expect(needsCredential(source, draft)).toBeFalsy()
  draft.config.url = 'https://example.invalid'
  expect(needsCredential(source, draft)).toBe(true)
  draft.config.secret = null
  expect(needsCredential(source, draft)).toBeFalsy()
  expect(source.config.url).toBe('********')
  const email = {
    ...source,
    type: 'email' as const,
    maskedFields: ['password'],
    config: { host: 'mail.example.invalid', port: 587, password: '********' },
  }
  const mail = notificationDraft(email)
  mail.config.port = 465
  expect(needsCredential(email, mail)).toBe(true)
  mail.config.password = 'replacement'
  expect(needsCredential(email, mail)).toBeFalsy()
})

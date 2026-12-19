import { expect, it } from 'vitest'
import { auditQuery, auditRange, auditTarget } from './audit-filters'

it('shares the applied filters with export, leaving pagination to the list', () => {
  const params = new URLSearchParams({
    category: 'auth',
    username: ' Alice ',
    clientIp: '::1',
    keyword: '100%_',
    action: 'login_failed',
    from: '2026-02-28T10:05',
    to: '2026-02-28T10:05:00',
    pageSize: '50',
    page: '3',
    extra: 'unused',
  })
  const query = auditQuery(params)
  expect(query?.filters).toEqual({
    category: 'auth',
    username: 'Alice',
    clientIp: '::1',
    keyword: '100%_',
    action: 'login_failed',
    dateFrom: '2026-02-28T10:05:00Z',
    dateTo: '2026-02-28T10:05:00.999999999Z',
  })
  expect(query?.list).toEqual({ ...query?.filters, limit: 50, offset: 100 })
})

it('does not broaden malformed or reversed date filters to all records', () => {
  expect(auditQuery(new URLSearchParams('from=2026-02-29T00:00'))).toBeUndefined()
  expect(
    auditQuery(new URLSearchParams('from=2026-02-28T00:01&to=2026-02-28T00:00')),
  ).toBeUndefined()
  expect(auditQuery(new URLSearchParams('to=invalid'))).toBeUndefined()
  expect(auditRange(7, new Date('2026-01-01T22:30:00-04:00'))).toEqual({
    from: '2025-12-27T00:00:00',
    to: '2026-01-02T23:59:59',
  })
})

it('links only to known, non-deleted target IDs', () => {
  const target = { targetType: 'backup_record', targetId: '12', action: 'restore' }
  expect(auditTarget(target)).toBe('/backup/records?recordId=12')
  expect(auditTarget({ ...target, targetType: 'task_template', action: 'apply' })).toBe(
    '/task-templates?templateId=12',
  )
  expect(auditTarget({ ...target, action: 'delete' })).toBeUndefined()
  expect(auditTarget({ ...target, targetType: '__proto__' })).toBeUndefined()
  expect(auditTarget({ ...target, targetId: '1&foo=2' })).toBeUndefined()
  const key = { ...target, targetType: 'api_key', action: 'enable' }
  expect(auditTarget(key)).toBeUndefined()
  expect(auditTarget(key, true)).toBe('/admin/api-keys?keyId=12')
  expect(auditTarget({ ...key, action: 'revoke' }, true)).toBeUndefined()
  expect(auditTarget({ ...target, targetType: 'user' }, true)).toBe('/admin/users?userId=12')
})

import { it, expect } from 'vitest'
import type { ComplianceTaskRow } from '../../types/reports'
import { filterRows, reportQuery } from './report-filters'

const tasks = [
  {
    taskId: 2,
    taskName: 'Orders',
    risk: 'at_risk',
    lastSuccessAt: '2026-12-01',
    verificationStatus: 'failed',
    nodePoolTag: 'Shop',
  },
  { taskId: 20, taskName: 'orders-copy', risk: 'ok', lastSuccessAt: '2026-12-03' },
  { taskId: 35, taskName: 'Photos', risk: 'at_risk' },
] as ComplianceTaskRow[]
it('keeps an exact ID separate from prefix matches and combines the filters', () => {
  expect(filterRows(tasks, { q: '#2' })).toEqual([tasks[0]])
  expect(filterRows(tasks, { q: ' SHOP ', risk: 'at_risk', verification: 'failed' })).toEqual([
    tasks[0],
  ])
  expect(filterRows(tasks, { q: 'orders', risk: 'ok', verification: 'failed' })).toEqual([])
})
it('separates tasks without a successful backup from backups awaiting verification', () => {
  expect(filterRows(tasks, { verification: 'no_backup' })).toEqual([tasks[2]])
  expect(filterRows(tasks, { verification: 'missing' })).toEqual([tasks[1]])
})
it('ignores invalid report links and limits search text', () => {
  const query = reportQuery(
    new URLSearchParams({ days: '500', risk: 'x', verification: 'x', q: 'a'.repeat(200) }),
  )
  expect(query).toEqual({ days: 30, risk: undefined, verification: undefined, q: 'a'.repeat(128) })
})

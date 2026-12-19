import { expect, it } from 'vitest'
import { capacity } from './capacity'

const usage = { targetId: 1, targetName: 'bucket', recordCount: 6, totalSize: 900 }
it('distinguishes a tight quota from available physical space', () => {
  expect(capacity({ ...usage, diskUsage: { total: 5000, used: 1000 } }, 1000)).toMatchObject({
    physical: true,
    rate: 0.2,
    diskWarning: false,
    quotaWarning: true,
    warning: true,
  })
})
it('derives usage from available bytes and keeps a real zero', () => {
  expect(capacity({ ...usage, diskUsage: { total: 1000, free: 150 } })).toMatchObject({
    physical: true,
    rate: 0.85,
    diskWarning: true,
    used: 850,
  })
  expect(capacity({ ...usage, diskUsage: { total: 100, used: 0 } }, 1000)).toMatchObject({
    physical: true,
    rate: 0,
  })
})
it('never presents a failed query as empty storage and permits over-quota values', () => {
  expect(capacity(null, 1000)).toMatchObject({ unavailable: true, rate: undefined })
  expect(capacity(undefined, 1000)).toMatchObject({ unavailable: false, rate: undefined })
  expect(capacity({ ...usage, capacityError: 'failed' }, 600)).toMatchObject({
    physical: false,
    rate: 1.5,
    quotaWarning: true,
    unavailable: true,
  })
})

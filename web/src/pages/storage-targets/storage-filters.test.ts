import { expect, it } from 'vitest'
import type { StorageTargetSummary } from '../../types/storage-targets'
import { matchesTarget, scopeTargets } from './storage-filters'

const target: StorageTargetSummary = {
  id: 3,
  name: 'Nightly',
  type: 's3',
  description: 'Cold storage',
  enabled: true,
  starred: true,
  lastTestStatus: 'success',
  updatedAt: '',
  quotaBytes: 1000,
}
it('combines exact target links with keyword and type filters', () => {
  const targets = [target, { ...target, id: 1 }]
  expect(scopeTargets(targets, new URLSearchParams('q=COLD&type=s3&storageTargetId=3'))).toEqual([
    target,
  ])
  expect(scopeTargets(targets, new URLSearchParams('q=NIGHT&type=local_disk'))).toEqual([])
})
it('separates pending or disabled targets from those needing attention', () => {
  expect(matchesTarget(target, undefined, 'attention')).toBe(false)
  expect(matchesTarget(target, null, 'attention')).toBe(true)
  expect(
    matchesTarget({ ...target, enabled: false, lastTestStatus: 'failed' }, null, 'attention'),
  ).toBe(false)
  expect(
    matchesTarget(
      target,
      { totalSize: 850, recordCount: 4, targetId: 3, targetName: 'Nightly' },
      'attention',
    ),
  ).toBe(true)
  expect(matchesTarget({ ...target, lastTestStatus: 'failed' }, undefined, 'attention')).toBe(true)
})

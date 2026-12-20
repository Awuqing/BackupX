import { expect, it } from 'vitest'
import { removeTargets } from './task-destinations'

it('promotes the next direct destination and never promotes a replica implicitly', () => {
  const assignment = { storageTargetIds: [1, 3, 5], replicationTargetIds: [2, 4] }
  expect(removeTargets(assignment, [1, 2])).toEqual({
    storageTargetIds: [3, 5],
    storageTargetId: 3,
    replicationTargetIds: [4],
  })
  expect(removeTargets(assignment, [1, 3, 5])).toEqual({
    storageTargetIds: [],
    storageTargetId: 0,
    replicationTargetIds: [2, 4],
  })
})

import { expect, it } from 'vitest'
import type { BackupTaskSummary } from '../../types/backup-tasks'
import { filterTaskScope } from './task-filters'

it('keeps fixed, implicit local and dynamically assigned tasks in the right group', () => {
  const tasks = [
    { id: 1, nodeId: 0 },
    { id: 2, nodeId: 3 },
    { id: 3, nodeId: 0, nodePoolTag: 'db & file' },
    { id: 4, nodeId: 7 },
  ] as BackupTaskSummary[]
  const matches = (params: string, local?: number) =>
    filterTaskScope(tasks, new URLSearchParams(params), local).map((task) => task.id)
  expect(matches('nodeId=3', 3)).toEqual([1, 2])
  expect(matches('nodeId=0')).toEqual([1])
  expect(matches('nodeId=0', 3)).toEqual([1])
  expect(matches('nodeId=7', 3)).toEqual([4])
  expect(matches('nodePool=db%20%26%20file', 3)).toEqual([3])
})

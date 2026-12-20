import { expect, it } from 'vitest'
import type { BackupTaskSummary } from '../../types/backup-tasks'
import { filterTaskScope } from './task-filters'

it('only flags active tasks that support scheduling but lack a verification schedule', () => {
  const tasks = [
    { id: 1, enabled: true, type: 'mysql', verificationSupported: false },
    { id: 2, enabled: true, type: 'mysql', verificationSupported: true },
    { id: 3, enabled: true, type: 'mongodb' },
    { id: 4, enabled: true, type: 'sqlserver' },
    { id: 5, enabled: false, type: 'file' },
    { id: 6, enabled: true, type: 'file', verifyEnabled: true, verifyCronExpr: '  ' },
    { id: 7, enabled: true, type: 'sqlite', verifyEnabled: true, verifyCronExpr: '@daily' },
  ] as BackupTaskSummary[]
  const matches = filterTaskScope(tasks, new URLSearchParams('protection=noVerification'))
  expect(matches.map((task) => task.id)).toEqual([2, 6])
})

it('includes replica-only references in the storage target task link', () => {
  const tasks: Partial<BackupTaskSummary>[] = [
    { id: 1, storageTargetId: 4 },
    { id: 2, storageTargetIds: [1, 4] },
    { id: 3, replicationTargetIds: [4, 12] },
    { id: 4, replicationTargetIds: [14] },
  ]
  const matches = filterTaskScope(
    tasks as BackupTaskSummary[],
    new URLSearchParams('storageTargetId=4'),
  )
  expect(matches.map((task) => task.id)).toEqual([1, 2, 3])
})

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

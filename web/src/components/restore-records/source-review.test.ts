import { expect, it } from 'vitest'
import type { BackupRecordDetail } from '../../types/backup-records'
import type { BackupTaskDetail } from '../../types/backup-tasks'
import { reviewRestoreSource } from './source-review'

const task = { type: 'postgresql', dbName: 'sales, audit', nodeId: 3 } as BackupTaskDetail
const record = {
  nodeId: 3,
  source: { type: 'postgresql', dbName: 'sales,audit' },
} as BackupRecordDetail

it('checks scope while leaving pool membership to the server', () => {
  expect(reviewRestoreSource(record, task)).toBe('match')
  expect(reviewRestoreSource(record, { ...task, dbName: 'sales' })).toBe('database')
  expect(reviewRestoreSource(record, { ...task, nodeId: 0 })).toBe('node')
  expect(reviewRestoreSource(record, { ...task, nodeId: 0, nodePoolTag: 'database' })).toBe('match')
  expect(reviewRestoreSource({ ...record, source: undefined }, task)).toBe('legacy')
  expect(reviewRestoreSource({ ...record, source: undefined, taskType: 'mysql' }, task)).toBe(
    'type',
  )
  expect(reviewRestoreSource({ ...record, sourceInvalid: true }, task)).toBe('invalid')
})

it('requires a different recovery path when any file source changes', () => {
  const item = { ...record, source: { type: 'file', sourcePaths: ['/a', '/b'] } }
  expect(reviewRestoreSource(item, { ...task, type: 'file', sourcePaths: ['/a', '/c'] })).toBe(
    'moved',
  )
  expect(reviewRestoreSource(item, { ...task, type: 'file', sourcePaths: ['/a', '/b'] })).toBe(
    'match',
  )
  expect(
    reviewRestoreSource(
      { ...record, source: { type: 'sqlite', dbPath: '/a' } },
      { ...task, type: 'sqlite', dbPath: '/b' },
    ),
  ).toBe('moved')
  expect(
    reviewRestoreSource(
      { ...record, source: { type: 'saphana', dbName: 'FIN', hanaKind: 'log' } },
      { ...task, type: 'saphana', dbName: 'FIN' },
    ),
  ).toBe('hana')
})

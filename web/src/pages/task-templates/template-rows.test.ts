import { expect, it } from 'vitest'
import type { BackupTaskPayload } from '../../types/backup-tasks'
import { defaultSource, parseTaskRows, rowIssue, taskVariables } from './template-rows'

const file = { type: 'file', sourcePath: '/old', sourcePaths: ['/a', '/b'] } as BackupTaskPayload
it('omits inherited values and explicitly replaces all file roots', () => {
  expect(defaultSource(file)).toBe('/a\n/b')
  expect(taskVariables({ name: ' Inherit ', source: '  ' }, file)).toEqual({ name: 'Inherit' })
  expect(
    taskVariables({ name: 'Site', source: ' /a b\r\n\n /c ', nodeId: 0, tags: ' west ' }, file),
  ).toEqual({ name: 'Site', sourcePaths: ['/a b', '/c'], nodeId: 0, tags: 'west' })
})
it('keeps SQLite paths and instance-wide databases separate', () => {
  const row = { name: 'DB', source: 'host', database: 'orders' }
  expect(taskVariables(row, { ...file, type: 'sqlite' })).toEqual({ name: 'DB', dbPath: 'host' })
  expect(taskVariables(row, { ...file, type: 'postgresql' })).toEqual({
    name: 'DB',
    dbHost: 'host',
    dbName: 'orders',
  })
  expect(taskVariables(row, { ...file, type: 'mysql', extraConfig: { mysqlPitr: true } })).toEqual({
    name: 'DB',
    dbHost: 'host',
  })
})
it('validates spreadsheet rows without dropping extra columns or duplicate names', () => {
  expect(parseTaskRows(' A\t db1 \t orders\r\n  \nB\t\t users', true)).toEqual({
    rows: [
      { name: 'A', source: 'db1', database: 'orders' },
      { name: 'B', source: '', database: 'users' },
    ],
  })
  expect(parseTaskRows(' A\thost\torders', false)).toEqual({ issue: 'pasteColumns' })
  expect(parseTaskRows('A\n'.repeat(101), false)).toEqual({ issue: 'pasteSize' })
  expect(rowIssue([{ name: 'A' }, { name: ' A ' }])).toEqual({ key: 'duplicate', row: 2 })
  expect(rowIssue([{ name: 'a'.repeat(101) }])).toEqual({ key: 'invalidName', row: 1 })
  expect(rowIssue([{ name: '  ' }])).toEqual({ key: 'invalidName', row: 1 })
})

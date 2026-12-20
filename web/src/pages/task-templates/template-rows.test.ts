import { expect, it } from 'vitest'
import type { BackupTaskPayload } from '../../types/backup-tasks'
import type { TaskTemplateDetail } from '../../services/task-templates'
import {
  defaultSource,
  parseTaskRows,
  rowIssue,
  taskVariables,
  updateTaskRow,
} from './template-rows'

const file = { type: 'file', sourcePath: '/old', sourcePaths: ['/a', '/b'] } as BackupTaskPayload

it('requires a new password per changed login and excludes it from pasted rows', () => {
  const detail = {
    payload: { type: 'mysql', dbHost: 'db.invalid', nodePoolTag: 'east', nodeId: 0 },
    maskedFields: ['dbPassword'],
  } as TaskTemplateDetail
  const row = { name: 'DB', source: ' db.invalid ', database: 'ledger' }
  expect(rowIssue([row], detail)).toBeUndefined()
  expect(rowIssue([{ ...row, nodeId: 0 }], detail)).toEqual({ key: 'needsPassword', row: 1 })
  expect(rowIssue([{ ...row, nodeId: 2, dbPassword: '********' }], detail)).toEqual({
    key: 'needsPassword',
    row: 1,
  })
  expect(rowIssue([row], { ...detail, maskedFields: [] })).toEqual({ key: 'needsPassword', row: 1 })
  const changed = { ...row, source: 'other.invalid', dbPassword: ' test-only ' }
  expect(rowIssue([changed], detail)).toBeUndefined()
  expect(taskVariables(changed, detail.payload).dbPassword).toBe(' test-only ')
  expect(updateTaskRow(changed, { nodeId: 3 }, detail.payload).dbPassword).toBeUndefined()
  expect(
    updateTaskRow(changed, { source: 'other2.invalid' }, detail.payload).dbPassword,
  ).toBeUndefined()
  expect(updateTaskRow(changed, { database: 'orders' }, detail.payload).dbPassword).toBe(
    ' test-only ',
  )
  expect(parseTaskRows('A\thost\torders\tsecret', true)).toEqual({ issue: 'pasteColumns' })
})
it('checks the tenant of a direct SAP HANA login in each row', () => {
  const detail = {
    payload: { type: 'saphana', dbHost: 'db.invalid', dbName: 'TENANT_A' },
    maskedFields: ['dbPassword'],
  } as TaskTemplateDetail
  const row = { name: 'DB', database: 'TENANT_B' }
  expect(rowIssue([row], detail)).toEqual({ key: 'needsPassword', row: 1 })
  const typed = { ...row, dbPassword: 'typed' }
  expect(updateTaskRow(typed, { database: 'TENANT_C' }, detail.payload).dbPassword).toBeUndefined()
  detail.payload.extraConfig = { viaSystemDB: true }
  expect(rowIssue([row], detail)).toBeUndefined()
  expect(updateTaskRow(typed, { database: 'TENANT_C' }, detail.payload).dbPassword).toBe('typed')
})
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

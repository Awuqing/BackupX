import { expect, it } from 'vitest'
import { databaseNameError } from './database-name'

it('keeps comma-separated lists separate from database connection options', () => {
  for (const type of ['mysql', 'postgresql'] as const) {
    expect(databaseNameError(type, '  , , ')).toBe('taskForm.databaseRequired')
    expect(databaseNameError(type, 'one;two')).toBe('taskForm.separator')
    expect(databaseNameError(type, 'one\ntwo')).toBe('taskForm.separator')
    expect(databaseNameError(type, 'one, sales team,账本')).toBeNull()
    expect(databaseNameError(type, '𠮷'.repeat(255))).toBeNull()
    expect(databaseNameError(type, '𠮷'.repeat(256))).toBe('taskForm.databaseLength')
  }
  expect(databaseNameError('mysql', 'app, -option')).toBe('taskForm.mysqlName')
  for (const name of ['one, host=example.invalid', 'Postgres://db', 'one, POSTGRESQL://db']) {
    expect(databaseNameError('postgresql', name)).toBe('taskForm.pgName')
  }
})

it('checks single database scope and uses SQL Server UTF-16 length', () => {
  for (const type of ['mongodb', 'saphana'] as const) {
    expect(databaseNameError(type, '账本_2026')).toBeNull()
    expect(databaseNameError(type, 'one,two')).toBe('taskForm.oneDatabase')
    expect(databaseNameError(type, '*')).toBe('taskForm.oneDatabase')
  }
  for (const name of ['one.users', 'a$', 'a b', 'a\\b', 'a/b', 'a"b']) {
    expect(databaseNameError('mongodb', name)).toBe('taskForm.mongoName')
  }
  expect(databaseNameError('saphana', 'A-B')).toBe('taskForm.hanaName')
  expect(databaseNameError('sqlserver', ' TempDB ')).toBe('taskForm.sqlTemp')
  expect(databaseNameError('sqlserver', '𠮷'.repeat(64))).toBeNull()
  expect(databaseNameError('sqlserver', '𠮷'.repeat(65))).toBe('taskForm.sqlLength')
  expect(databaseNameError('sqlserver', 'one,two')).toBe('taskForm.singleDb')
})

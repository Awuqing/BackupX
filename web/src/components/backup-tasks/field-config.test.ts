import i18n from '../../i18n'
import { describe, expect, it } from 'vitest'
import {
  getBackupTaskStatusColor,
  getBackupTaskStatusLabel,
  getBackupTaskTypeLabel,
  getDefaultPort,
  isDatabaseBackupTask,
  isFileBackupTask,
  isSQLiteBackupTask,
} from './field-config'

describe('backup task field config', () => {
  const t = i18n.getFixedT('zh-CN')
  const en = i18n.getFixedT('en-US')
  it('translates file and status labels while keeping database names', () => {
    expect(getBackupTaskTypeLabel('file', en)).toBe('Files and folders')
    expect(getBackupTaskTypeLabel('sqlserver', en)).toBe('SQL Server (VDI)')
    expect(getBackupTaskStatusLabel('running', en)).toBe('Running')
  })
  it('returns readable task labels', () => {
    expect(getBackupTaskTypeLabel('file', t)).toBe('文件目录')
    expect(getBackupTaskTypeLabel('postgresql', t)).toBe('PostgreSQL')
  })

  it('classifies task types correctly', () => {
    expect(isFileBackupTask('file')).toBe(true)
    expect(isSQLiteBackupTask('sqlite')).toBe(true)
    expect(isDatabaseBackupTask('mysql')).toBe(true)
    expect(isDatabaseBackupTask('postgresql')).toBe(true)
    expect(isDatabaseBackupTask('file')).toBe(false)
    expect(isDatabaseBackupTask('sqlserver')).toBe(true)
    expect(getBackupTaskTypeLabel('sqlserver', t)).toBe('SQL Server (VDI)')
    expect(getDefaultPort('sqlserver')).toBe(1433)
  })

  it('returns expected status meta and default ports', () => {
    expect(getBackupTaskStatusLabel('success', t)).toBe('成功')
    expect(getBackupTaskStatusColor('failed')).toBe('red')
    expect(getDefaultPort('mysql')).toBe(3306)
    expect(getDefaultPort('postgresql')).toBe(5432)
  })
})

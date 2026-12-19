import type { BackupTaskType } from '../../types/backup-tasks'

// 手填、发现和模板覆盖都要遵循服务端 ValidateDatabaseScope 的库名约束。
export function databaseNameError(kind: BackupTaskType, raw: string) {
  const name = raw.trim()
  if (!name) return 'taskForm.databaseRequired'
  if (Array.from(raw).length > 255) return 'taskForm.databaseLength'
  if (kind === 'sqlserver') {
    if (/[,\r\n]/.test(raw) || raw.includes('\0')) return 'taskForm.singleDb'
    if (raw.length > 128) return 'taskForm.sqlLength'
    if (name.toLowerCase() === 'tempdb') return 'taskForm.sqlTemp'
  }
  if (kind === 'mysql' || kind === 'postgresql') {
    if (/[;\r\n]/.test(raw) || raw.includes('\0')) return 'taskForm.separator'
    const names = name
      .split(',')
      .map((part) => part.trim())
      .filter(Boolean)
    if (!names.length) return 'taskForm.databaseRequired'
    if (kind === 'mysql' && names.some((db) => db.startsWith('-'))) return 'taskForm.mysqlName'
    if (
      kind === 'postgresql' &&
      names.some((db) => db.includes('=') || /^postgres(?:ql)?:\/\//i.test(db))
    )
      return 'taskForm.pgName'
  }
  if (kind === 'mongodb' || kind === 'saphana') {
    if (/[,;\r\n*]/.test(name) || name.includes('\0')) return 'taskForm.oneDatabase'
    if (kind === 'mongodb' && /[.\\/$ "]/.test(name)) return 'taskForm.mongoName'
    if (kind === 'saphana' && !/^[\p{L}\p{Nd}_]+$/u.test(name)) return 'taskForm.hanaName'
  }
  return null
}

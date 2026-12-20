import type { TFunction } from 'i18next'
import type { BackupCompression, BackupTaskStatus, BackupTaskType } from '../../types/backup-tasks'

const databaseOptions = [
  { label: 'MySQL', value: 'mysql' },
  { label: 'SQLite', value: 'sqlite' },
  { label: 'PostgreSQL', value: 'postgresql' },
  { label: 'SAP HANA', value: 'saphana' },
  { label: 'MongoDB', value: 'mongodb' },
  { label: 'SQL Server (VDI)', value: 'sqlserver' },
] as const

export function backupTaskTypeOptions(t: TFunction) {
  return [{ label: t('backup.typeFile'), value: 'file' as const }, ...databaseOptions]
}

export function backupCompressionOptions(t: TFunction) {
  return (['gzip', 'zstd', 'none'] as const).map((value) => ({
    label: getCompressionLabel(value, t),
    value,
  }))
}

export function getBackupTaskTypeLabel(type: string, t: TFunction) {
  return type === 'file'
    ? t('backup.typeFile')
    : (databaseOptions.find((item) => item.value === type)?.label ?? type)
}

export function getBackupTaskStatusLabel(status: BackupTaskStatus, t: TFunction) {
  switch (status) {
    case 'idle':
      return t('backup.idle')
    case 'running':
      return t('records.statusRunning')
    case 'success':
      return t('records.statusSuccess')
    case 'failed':
      return t('records.statusFailed')
    default:
      return status
  }
}

export function getBackupTaskStatusColor(status: BackupTaskStatus) {
  switch (status) {
    case 'success':
      return 'green'
    case 'failed':
      return 'red'
    case 'running':
      return 'arcoblue'
    default:
      return 'gray'
  }
}

export function isFileBackupTask(type: BackupTaskType) {
  return type === 'file'
}

export function isSQLiteBackupTask(type: BackupTaskType) {
  return type === 'sqlite'
}

export function isDatabaseBackupTask(type: BackupTaskType) {
  return (
    type === 'mysql' ||
    type === 'postgresql' ||
    type === 'saphana' ||
    type === 'mongodb' ||
    type === 'sqlserver'
  )
}

export function getDefaultPort(type: BackupTaskType) {
  switch (type) {
    case 'mysql':
      return 3306
    case 'postgresql':
      return 5432
    case 'saphana':
      return 30015
    case 'mongodb':
      return 27017
    case 'sqlserver':
      return 1433
    default:
      return 0
  }
}

export function getCompressionLabel(compression: BackupCompression, t: TFunction) {
  switch (compression) {
    case 'gzip':
      return 'Gzip'
    case 'zstd':
      return 'Zstd'
    default:
      return t('backup.noCompression')
  }
}

/** SAP HANA 备份级别选项 */
export function sapHanaBackupLevelOptions(t: TFunction) {
  return [
    { label: t('taskForm.hanaFull'), value: 'full' },
    { label: t('taskForm.hanaIncremental'), value: 'incremental' },
    { label: t('taskForm.hanaDifferential'), value: 'differential' },
  ]
}

/** SAP HANA 备份类型选项 */
export function sapHanaBackupTypeOptions(t: TFunction) {
  return [
    { label: t('taskForm.hanaData'), value: 'data' },
    { label: t('taskForm.hanaLog'), value: 'log' },
  ]
}

/** SAP HANA 扩展配置默认值 */
export interface SapHanaExtraConfig {
  viaSystemDB?: boolean
  backupType?: 'data' | 'log'
  backupLevel?: 'full' | 'incremental' | 'differential'
  backupChannels?: number
  maxRetries?: number
  instanceNumber?: string
}

export function isSapHanaBackupTask(type: BackupTaskType) {
  return type === 'saphana'
}

export function defaultSapHanaExtraConfig(): SapHanaExtraConfig {
  return {
    backupType: 'data',
    backupLevel: 'full',
    backupChannels: 1,
    maxRetries: 3,
    instanceNumber: '',
  }
}

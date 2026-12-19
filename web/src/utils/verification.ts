import type { BackupTaskSummary } from '../types/backup-tasks'

export function supportsVerification(type?: string, pitr = false) {
  return type !== 'sqlserver' && type !== 'mongodb' && !pitr
}

export function canScheduleVerification(task: BackupTaskSummary) {
  return task.verificationSupported ?? supportsVerification(task.type)
}

export function supportsDeepMode(type?: string) {
  return type === 'file' || type === 'sqlite'
}

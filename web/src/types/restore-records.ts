import type { BackupLogEvent } from './backup-records'

export type RestoreRecordStatus = 'running' | 'success' | 'failed'

export interface RestoreSource {
  targetId: number
  name: string
  type: string
  enabled: boolean
  matched: number
  required: number
  selectable: boolean
}

export interface RestoreOptions {
  newDirectoryOnly?: true
  confirmHanaClearLog?: true
  expectedTaskUpdatedAt?: string
  sourceTargetId?: number
  selectedPaths?: string[]
  targetPath?: string
  restoreTime?: string
}

export interface RestoreRecordSummary {
  selectedPathCount?: number
  newDirectoryOnly?: boolean
  hanaClearLogConfirmed?: boolean
  sourceTargetId?: number
  sourceTargetName?: string
  restoreTime?: string
  id: number
  backupRecordId: number
  taskId: number
  taskName: string
  nodeId: number
  nodeName?: string
  status: RestoreRecordStatus
  errorMessage: string
  durationSeconds: number
  startedAt: string
  completedAt?: string
  triggeredBy: string
  backupFileName?: string
}

export interface RestoreRecordDetail extends RestoreRecordSummary {
  targetPath?: string
  logContent: string
  logEvents?: BackupLogEvent[]
}

export interface RestoreRecordListFilter {
  taskId?: number
  backupRecordId?: number
  status?: RestoreRecordStatus | ''
  dateFrom?: string
  dateTo?: string
}

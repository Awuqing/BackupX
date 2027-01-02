export type BackupRecordStatus = 'running' | 'success' | 'failed'

export interface BackupLogEvent {
  recordId: number
  sequence: number
  level: string
  message: string
  timestamp: string
  completed: boolean
  status: string
  progress?: {
    targetName: string
    bytesSent: number
    totalBytes: number
    speedBps: number
    percent: number
  }
}

export interface BackupRecordSummary {
  id: number
  taskId: number
  taskName: string
  storageTargetId: number
  storageTargetName: string
  status: BackupRecordStatus
  uploadedTargets?: number
  failedTargets?: number
  fileName: string
  fileSize: number
  checksum: string
  storagePath: string
  storageTransferMode?: 'direct' | 'master_relay'
  durationSeconds: number
  errorMessage: string
  startedAt: string
  completedAt?: string
  locked: boolean
  backupKind: 'full' | 'differential' | 'repository' | 'binlog'
}

export interface BackupRecordContentEntry {
  path: string
  size: number
  isDir: boolean
}

export interface BackupRecordContents {
  recordId: number
  total: number
  truncated: boolean
  basedOnFull?: number
  entries: BackupRecordContentEntry[]
}

export interface StorageUploadResultItem {
  storageTargetId: number
  storageTargetName: string
  status: 'success' | 'failed'
  storagePath?: string
  fileSize?: number
  transferMode?: 'direct' | 'master_relay'
  error?: string
}

export interface BackupSource {
  type: string
  sourcePaths?: string[]
  dbName?: string
  dbPath?: string
  hanaKind?: 'full' | 'incremental' | 'differential' | 'log'
}

export interface BackupRecordDetail extends BackupRecordSummary {
  source?: BackupSource
  sourceInvalid?: boolean
  nodeId?: number
  nodeName?: string
  nodeOS?: string
  nodeLocal?: boolean
  taskType?: string
  storageTargetType?: string
  baseRecordId?: number
  hasManifest?: boolean
  mysqlCheckpoint?: { baselineAt: string; capturedAt: string; full: boolean }
  logContent: string
  logEvents?: BackupLogEvent[]
  storageUploadResults?: StorageUploadResultItem[]
}

export interface BackupRecordListFilter {
  nodeId?: number
  taskId?: number
  status?: BackupRecordStatus | ''
  dateFrom?: string
  dateTo?: string
}

export interface BackupRecordPageQuery extends BackupRecordListFilter {
  page: number
  pageSize: number
  storageTargetId?: number
  additionalTargetId?: number
  locked?: boolean
  partial?: boolean
  backupKind?: BackupRecordSummary['backupKind']
  q?: string
}

export interface RecordPage<T> {
  items: T[]
  counts: Partial<Record<BackupRecordStatus, number>>
  total: number
  page: number
  pageSize: number
}

export type BackupRecordPage = RecordPage<BackupRecordSummary>

export interface ArchiveConflict {
  recordId: number
  targetId: number
  otherId: number
  replica: boolean
  taskId?: number
}

export type ArchiveConflictPage = Omit<RecordPage<ArchiveConflict>, 'counts'>

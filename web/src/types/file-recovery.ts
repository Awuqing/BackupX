import type { BackupRecordSummary } from './backup-records'

export type FilePoint = Pick<
  BackupRecordSummary,
  'id' | 'taskId' | 'startedAt' | 'locked' | 'fileSize'
> & {
  backupKind: Exclude<BackupRecordSummary['backupKind'], 'binlog'>
  baseRecordId?: number
  nodeId: number
  hasManifest: boolean
}

export interface CursorPage<T> {
  items: T[]
  nextBeforeId?: number
}

export interface CatalogEntry {
  path: string
  isDir: boolean
  linkTarget?: string
  size: number
  files: number
  mode: number
  modifiedAt?: string
}

export type FileChange = 'added' | 'modified' | 'removed' | 'unchanged'
export interface CatalogRow extends CatalogEntry {
  change?: FileChange
  previous?: CatalogEntry
}

export interface FileQuery {
  taskId: number
  recordId: number
  compareId?: number
  directory: string
  openSingleRoot?: boolean
  exactName?: boolean
  keyword: string
  kind: '' | 'file' | 'directory' | 'link'
  change: '' | 'changed' | FileChange
  order: 'path' | 'size' | 'modified'
  page: number
  pageSize: number
}

export interface FilePage {
  point: FilePoint
  compare?: FilePoint
  nodeLocal: boolean
  sourcePaths?: string[]
  directory: CatalogEntry
  entries: CatalogRow[]
  changes?: Record<FileChange, number>
  page: number
  pageSize: number
  total: number
}

export type FileHistoryQuery = { taskId: number } & (
  { path: string; anchorId: number } | { keyword: string }
)

export interface FileVersion {
  point: FilePoint
  status: 'present' | 'absent' | 'differentSource' | 'unavailable'
  sourcePaths?: string[]
  total: number
  matches?: CatalogEntry[]
}

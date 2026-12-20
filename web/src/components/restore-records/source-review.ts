import type { BackupRecordDetail } from '../../types/backup-records'
import type { BackupTaskDetail } from '../../types/backup-tasks'

function databaseScope(kind: string, names = '') {
  return kind === 'postgresql' || kind === 'mysql'
    ? names
        .split(',')
        .map((item) => item.trim())
        .filter(Boolean)
        .join(',')
    : names.trim()
}

// 旧记录可能只有对象路径中的备份类型。最终检查仍由 Master 在入队和下发时执行。
export function reviewRestoreSource(record: BackupRecordDetail, task: BackupTaskDetail) {
  const source = record.source
  const kind = source?.type || record.taskType
  if (record.sourceInvalid) return 'invalid'
  if (kind && kind !== task.type) return 'type'
  if (task.type === 'file') {
    if (!source) return 'legacy'
    const paths = task.sourcePaths?.length ? task.sourcePaths : [task.sourcePath]
    return paths.length !== source.sourcePaths?.length ||
      paths.some((item, index) => item !== source.sourcePaths?.[index])
      ? 'moved'
      : 'match'
  }
  if (task.type === 'sqlite') {
    if (!source) return 'legacy'
    return source.dbPath && source.dbPath === task.dbPath?.trim() ? 'match' : 'moved'
  }
  if (record.nodeId && !record.nodeLocal && !task.nodePoolTag && record.nodeId !== task.nodeId)
    return 'node'
  if (!source) return 'legacy'
  if (
    !source.dbName ||
    databaseScope(task.type, source.dbName) !== databaseScope(task.type, task.dbName)
  )
    return 'database'
  if (source.type === 'saphana' && source.hanaKind !== 'full') return 'hana'
  return 'match'
}

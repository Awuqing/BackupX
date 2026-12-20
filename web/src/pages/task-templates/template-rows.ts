import type { BackupTaskPayload } from '../../types/backup-tasks'
import type { TaskTemplateDetail, TaskTemplateVariables } from '../../services/task-templates'
import { hasDatabasePassword } from '../../components/backup-tasks/database-login'
import { databaseNameError } from '../../components/backup-tasks/database-name'

export const templateLimit = 100

export interface TaskRow {
  name: string
  source?: string
  database?: string
  dbPassword?: string
  tags?: string
  nodeId?: number
}

export function needsRowPassword(row: TaskRow, { payload, maskedFields }: TaskTemplateDetail) {
  if (payload.type === 'file' || payload.type === 'sqlite') return false
  if (!maskedFields?.includes('dbPassword')) return true
  const host = row.source?.trim()
  if (host && host !== payload.dbHost.trim()) return true
  if (
    isDirectHana(payload) &&
    row.database?.trim() &&
    row.database.trim() !== payload.dbName.trim()
  )
    return true
  return (
    row.nodeId !== undefined &&
    (row.nodeId !== (payload.nodeId ?? 0) || !!payload.nodePoolTag?.trim())
  )
}

function isDirectHana(payload: BackupTaskPayload) {
  return payload.type === 'saphana' && payload.extraConfig?.viaSystemDB !== true
}

export function updateTaskRow(
  row: TaskRow,
  patch: Partial<TaskRow>,
  payload: BackupTaskPayload,
): TaskRow {
  const next = { ...row, ...patch }
  if (
    next.nodeId !== row.nodeId ||
    next.source !== row.source ||
    (isDirectHana(payload) && next.database !== row.database)
  )
    next.dbPassword = undefined
  return next
}

export function wholeInstance(payload: BackupTaskPayload) {
  return payload.type === 'mysql' && payload.extraConfig?.mysqlPitr === true
}

export function defaultSource(payload: BackupTaskPayload) {
  if (payload.type === 'file')
    return payload.sourcePaths?.length ? payload.sourcePaths.join('\n') : payload.sourcePath
  return payload.type === 'sqlite' ? payload.dbPath : payload.dbHost
}

export function taskVariables(row: TaskRow, payload: BackupTaskPayload) {
  const value: TaskTemplateVariables = { name: row.name.trim() }
  if (row.nodeId !== undefined) value.nodeId = row.nodeId
  if (row.tags?.trim()) value.tags = row.tags.trim()
  const source = row.source?.trim()
  if (payload.type === 'file') {
    if (source)
      value.sourcePaths = source
        .split(/\r?\n/)
        .map((path) => path.trim())
        .filter(Boolean)
  } else if (payload.type === 'sqlite') {
    if (source) value.dbPath = source
  } else {
    if (source) value.dbHost = source
    if (hasDatabasePassword(row.dbPassword)) value.dbPassword = row.dbPassword
    if (!wholeInstance(payload) && row.database?.trim()) value.dbName = row.database.trim()
  }
  return value
}

export function rowIssue(rows: TaskRow[], detail?: TaskTemplateDetail) {
  const names = new Set<string>()
  for (const [index, row] of rows.entries()) {
    const name = row.name.trim()
    if (!name || Array.from(name).length > 100) return { key: 'invalidName', row: index + 1 }
    if (names.has(name)) return { key: 'duplicate', row: index + 1 }
    if (detail && needsRowPassword(row, detail) && !hasDatabasePassword(row.dbPassword)) {
      return { key: 'needsPassword', row: index + 1 }
    }
    const payload = detail?.payload
    if (
      payload &&
      payload.type !== 'file' &&
      payload.type !== 'sqlite' &&
      !wholeInstance(payload)
    ) {
      const reason = databaseNameError(payload.type, row.database?.trim() || payload.dbName)
      if (reason) return { key: 'invalidDatabase', row: index + 1, reason }
    }
    names.add(name)
  }
}

// 从电子表格粘贴时只接受明确的列，避免悄悄忽略用户提供的覆盖值。
export function parseTaskRows(text: string, databaseColumn: boolean) {
  const lines = text.split(/\r?\n/).filter((line) => line.trim())
  if (!lines.length || lines.length > templateLimit) return { issue: 'pasteSize' } as const
  const rows: TaskRow[] = []
  for (const line of lines) {
    const fields = line.split('\t').map((value) => value.trim())
    if (fields.length > (databaseColumn ? 3 : 2)) return { issue: 'pasteColumns' } as const
    const [name, source, database] = fields
    rows.push({ name, source, database })
  }
  return { rows }
}

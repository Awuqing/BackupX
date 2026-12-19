import type { BackupTaskPayload } from '../../types/backup-tasks'
import type { TaskTemplateVariables } from '../../services/task-templates'

export const templateLimit = 100

export interface TaskRow {
  name: string
  source?: string
  database?: string
  tags?: string
  nodeId?: number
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
    if (!wholeInstance(payload) && row.database?.trim()) value.dbName = row.database.trim()
  }
  return value
}

export function rowIssue(rows: TaskRow[]) {
  const names = new Set<string>()
  for (const [index, row] of rows.entries()) {
    const name = row.name.trim()
    if (!name || Array.from(name).length > 100) return { key: 'invalidName', row: index + 1 }
    if (names.has(name)) return { key: 'duplicate', row: index + 1 }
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

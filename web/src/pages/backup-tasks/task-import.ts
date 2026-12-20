import type { TaskImportResult } from '../../services/backup-tasks'

type Fields = Record<string, unknown>
export interface TaskFile {
  version: string
  tasks: Fields[]
}

export const taskFileLimit = 1024 * 1024
export class TaskFileError extends Error {}
function isObject(value: unknown): value is Fields {
  return value !== null && typeof value === 'object' && !Array.isArray(value)
}

export async function readTaskFile(file: File): Promise<TaskFile> {
  if (file.size > taskFileLimit) throw new TaskFileError('transfer.tooLarge')
  let raw: unknown
  try {
    raw = JSON.parse((await file.text()).replace(/^\uFEFF/, ''), (key, value) => {
      if (/password|secret|token|accessKey/i.test(key)) throw new TaskFileError('transfer.embedded')
      return value
    })
  } catch (cause) {
    if (cause instanceof TaskFileError) throw cause
    throw new TaskFileError('transfer.invalid')
  }
  if (
    !isObject(raw) ||
    !Array.isArray(raw.tasks) ||
    !raw.tasks.length ||
    !raw.tasks.every(isObject)
  )
    throw new TaskFileError('transfer.invalid')
  if (raw.version !== undefined && raw.version !== 'v1' && raw.version !== 'v2')
    throw new TaskFileError('transfer.version')
  return { version: raw.version ?? 'v1', tasks: raw.tasks }
}

export function canImport(item: TaskImportResult) {
  return item.success && !item.skipped
}

// 只确认已预览通过的行。重名或失败的行即使在两次请求之间变得可用也不能被额外创建。
export function confirmTaskImport(
  file: TaskFile,
  preview: TaskImportResult[],
  passwords: Map<number, string>,
  pauseOnImport: boolean,
) {
  const tasks: Fields[] = []
  const credentials: [string, string][] = []
  if (!matchesTaskFile(file, preview)) throw new TaskFileError('transfer.mismatch')
  for (const row of preview) {
    if (!canImport(row)) continue
    tasks.push(file.tasks[row.position - 1])
    if (row.needsPassword) {
      const password = passwords.get(row.position)
      if (!password?.trim() || password.trim() === '********')
        throw new TaskFileError('transfer.missing')
      credentials.push([row.name, password])
    }
  }
  if (!tasks.length) throw new TaskFileError('transfer.none')
  const result = {
    version: file.version,
    tasks,
    pauseOnImport,
    databasePasswords: Object.fromEntries(credentials),
  }
  if (new Blob([JSON.stringify(result)]).size > taskFileLimit)
    throw new TaskFileError('transfer.tooLarge')
  return result
}

export function matchesTaskFile(file: TaskFile, rows: TaskImportResult[]) {
  return (
    rows.length === file.tasks.length &&
    rows.every((row, i) => {
      const name = file.tasks[i].name
      return row.position === i + 1 && row.name === (typeof name === 'string' ? name.trim() : '')
    })
  )
}

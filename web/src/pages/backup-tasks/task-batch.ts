import type { BatchResult } from '../../services/backup-tasks'

export type BatchAction = 'run' | 'enable' | 'disable'

interface BatchRow {
  id: number
  name: string
  state: 'accepted' | 'rejected' | 'unknown'
  recordId?: number
  error?: string
}

export interface TaskBatch {
  action: BatchAction
  rows: BatchRow[]
  error?: string
}

// 以提交时的任务范围为准。缺失、重复或未确认的结果需先核对，避免误判成功或重复触发。
export function taskBatchRows(
  ids: number[],
  tasks: { id: number; name: string }[],
  results: BatchResult[],
): BatchRow[] {
  const names = new Map(tasks.map((item) => [item.id, item.name]))
  const byId = new Map<number, BatchResult | undefined>()
  for (const result of results) {
    if (!result) continue
    byId.set(result.id, byId.has(result.id) ? undefined : result)
  }
  return ids.map((id) => {
    const item = byId.get(id)
    const name = names.get(id) ?? item?.name ?? ''
    if (!item || item.unconfirmed || typeof item.success !== 'boolean')
      return { id, name, state: 'unknown' }
    if (!item.success) return { id, name, state: 'rejected', error: item.error }
    const recordId = item.recordId
    return {
      id,
      name,
      state: 'accepted',
      recordId: recordId && recordId > 0 && Number.isSafeInteger(recordId) ? recordId : undefined,
    }
  })
}

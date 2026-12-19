import { useLiveQuery } from '../../hooks/useLiveQuery'
import type { RecordPage } from '../../types/backup-records'

export function useRecordPage<Q, T>(
  query: Q,
  load: (query: Q, signal: AbortSignal) => Promise<RecordPage<T>>,
  events: ReadonlySet<string>,
  failure: string,
) {
  return useLiveQuery(query, load, events, failure, (page) => !!page.counts.running)
}

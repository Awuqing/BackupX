import type {
  CursorPage,
  FileHistoryQuery,
  FilePage,
  FilePoint,
  FileQuery,
  FileVersion,
} from '../types/file-recovery'
import { http, type ApiEnvelope, unwrapApiEnvelope } from './http'

export async function listFilePoints(
  taskId: number,
  beforeId: number | undefined,
  signal: AbortSignal,
) {
  const response = await http.get<ApiEnvelope<CursorPage<FilePoint>>>(
    '/backup/records/file-points',
    {
      params: { taskId, beforeId },
      signal,
    },
  )
  return unwrapApiEnvelope(response.data)
}

// 查询条件中可能包含用户的归档路径，始终使用请求体传递。
export async function browseFiles({ recordId, ...query }: FileQuery, signal: AbortSignal) {
  const response = await http.post<ApiEnvelope<FilePage>>(
    `/backup/records/${recordId}/files`,
    query,
    { signal },
  )
  return unwrapApiEnvelope(response.data)
}

export async function listFileHistory(
  query: FileHistoryQuery,
  beforeId: number | undefined,
  signal: AbortSignal,
) {
  const response = await http.post<ApiEnvelope<CursorPage<FileVersion>>>(
    '/backup/records/file-history',
    { ...query, beforeId },
    { signal },
  )
  return unwrapApiEnvelope(response.data)
}

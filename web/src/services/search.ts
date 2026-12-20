import { http, type ApiEnvelope, unwrapApiEnvelope } from './http'

export type SearchKind = 'task' | 'record' | 'storage' | 'node'

export interface SearchResultItem {
  kind: SearchKind
  id: number
  title: string
  subtitle?: string
  highlight?: string
  url: string
}

export interface SearchResult {
  query: string
  tasks: SearchResultItem[]
  records: SearchResultItem[]
  storage: SearchResultItem[]
  nodes: SearchResultItem[]
  totalCount: number
  unavailable?: SearchKind[]
}

export async function globalSearch(query: string, signal?: AbortSignal): Promise<SearchResult> {
  const response = await http.get<ApiEnvelope<SearchResult>>('/search', {
    params: { q: query },
    signal,
  })
  return unwrapApiEnvelope(response.data)
}

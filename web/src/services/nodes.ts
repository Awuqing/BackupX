import { http, type ApiEnvelope, unwrapApiEnvelope } from './http'
import type {
  NodeSummary,
  NodeRemovalPreview,
  DirEntry,
  BatchCreateResult,
  InstallTokenInput,
  InstallTokenResult,
} from '../types/nodes'

export async function listNodes(signal?: AbortSignal) {
  const response = await http.get<ApiEnvelope<NodeSummary[]>>('/nodes', { signal })
  return unwrapApiEnvelope(response.data)
}

export async function getNode(id: number) {
  const response = await http.get<ApiEnvelope<NodeSummary>>(`/nodes/${id}`)
  return unwrapApiEnvelope(response.data)
}

export async function createNode(name: string) {
  const response = await http.post<ApiEnvelope<{ token: string }>>('/nodes', { name })
  return unwrapApiEnvelope(response.data)
}

export interface NodeUpdateInput {
  name: string
  labels?: string
  maxConcurrent?: number
  bandwidthLimit?: string
}

export async function updateNode(id: number, data: NodeUpdateInput) {
  const response = await http.put<ApiEnvelope<NodeSummary>>(`/nodes/${id}`, data)
  return unwrapApiEnvelope(response.data)
}

export async function previewNodeRemoval(id: number, signal?: AbortSignal) {
  const response = await http.get<ApiEnvelope<NodeRemovalPreview>>(`/nodes/${id}/delete-preview`, {
    signal,
  })
  return unwrapApiEnvelope(response.data)
}

export async function deleteNode(id: number, expectedName?: string) {
  const response = await http.delete<ApiEnvelope<null>>(`/nodes/${id}`, {
    params: { expectedName },
  })
  return unwrapApiEnvelope(response.data)
}

export async function listNodeDirectory(nodeId: number, path: string, signal?: AbortSignal) {
  const response = await http.get<ApiEnvelope<DirEntry[]>>(`/nodes/${nodeId}/fs/list`, {
    params: { path },
    signal,
    timeout: 20000,
  })
  return unwrapApiEnvelope(response.data) ?? []
}

export async function batchCreateNodes(names: string[]) {
  const response = await http.post<ApiEnvelope<BatchCreateResult[]>>('/nodes/batch', { names })
  return unwrapApiEnvelope(response.data)
}

export async function createInstallToken(nodeId: number, input: InstallTokenInput) {
  const response = await http.post<ApiEnvelope<InstallTokenResult>>(
    `/nodes/${nodeId}/install-tokens`,
    input,
  )
  return unwrapApiEnvelope(response.data)
}

export async function rotateNodeToken(nodeId: number, revokePrevious: boolean) {
  const response = await http.post<ApiEnvelope<{ newToken: string; previousRevoked?: boolean }>>(
    `/nodes/${nodeId}/rotate-token`,
    undefined,
    { params: { revokePrevious } },
  )
  return unwrapApiEnvelope(response.data)
}

export async function fetchScriptPreview(
  nodeId: number,
  params: {
    mode: string
    arch: string
    agentVersion: string
    downloadSrc: string
    agentMasterUrl?: string
    proxyUrl?: string
    caCertFile?: string
  },
) {
  const response = await http.get<string>(`/nodes/${nodeId}/install-script-preview`, {
    params,
    responseType: 'text',
  })
  return response.data
}

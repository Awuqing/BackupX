import { http } from './http'
import type {
  GoogleDriveAuthStartResult,
  GoogleDriveCallbackResult,
  StorageAmounts,
  StorageConnectionTestResult,
  StorageRemovalPreview,
  StorageTestOptions,
  StorageTargetDetail,
  StorageTargetPayload,
  StorageTargetSummary,
} from '../types/storage-targets'

interface ApiEnvelope<T> {
  code: string | number
  message: string
  data: T
}

function unwrap<T>(response: ApiEnvelope<T>) {
  return response.data
}

export async function listStorageTargets(signal?: AbortSignal, includeUsage = false) {
  const response = await http.get<ApiEnvelope<StorageTargetSummary[]>>('/storage-targets', {
    params: includeUsage ? { includeUsage: true } : undefined,
    signal,
  })
  return unwrap(response.data)
}

export async function getStorageTarget(id: number) {
  const response = await http.get<ApiEnvelope<StorageTargetDetail>>(`/storage-targets/${id}`)
  return unwrap(response.data)
}

function formPayload(payload: StorageTargetPayload) {
  return { ...payload, passwordFormat: 'plain' }
}

export async function createStorageTarget(payload: StorageTargetPayload) {
  const response = await http.post<ApiEnvelope<StorageTargetDetail>>(
    '/storage-targets',
    formPayload(payload),
  )
  return unwrap(response.data)
}

export async function updateStorageTarget(id: number, payload: StorageTargetPayload) {
  const response = await http.put<ApiEnvelope<StorageTargetDetail>>(
    `/storage-targets/${id}`,
    formPayload(payload),
  )
  return unwrap(response.data)
}

export async function previewStorageRemoval(id: number, signal?: AbortSignal) {
  const response = await http.get<ApiEnvelope<StorageRemovalPreview>>(
    `/storage-targets/${id}/delete-preview`,
    { signal },
  )
  return unwrap(response.data)
}

export async function deleteStorageTarget(id: number, expectedUpdatedAt: string) {
  const response = await http.delete<ApiEnvelope<{ deleted: boolean }>>(`/storage-targets/${id}`, {
    params: { expectedUpdatedAt },
  })
  return unwrap(response.data)
}

export async function testStorageTarget(
  payload: StorageTargetPayload,
  { targetId, saved, signal }: StorageTestOptions,
) {
  if (targetId && saved) return testSavedStorageTarget(targetId, signal)
  const response = await http.post<ApiEnvelope<StorageConnectionTestResult>>(
    targetId ? `/storage-targets/${targetId}/test-draft` : '/storage-targets/test',
    formPayload(payload),
    { timeout: 30000, signal },
  )
  return unwrap(response.data)
}

export async function testSavedStorageTarget(id: number, signal?: AbortSignal) {
  const response = await http.post<ApiEnvelope<StorageConnectionTestResult>>(
    `/storage-targets/${id}/test`,
    undefined,
    { timeout: 30000, signal },
  )
  return unwrap(response.data)
}

export async function startGoogleDriveAuth(
  payload: StorageTargetPayload,
  targetId?: number,
  signal?: AbortSignal,
) {
  const response = await http.post<ApiEnvelope<GoogleDriveAuthStartResult>>(
    '/storage-targets/google-drive/auth-url',
    {
      ...payload,
      targetId,
    },
    { signal },
  )
  return unwrap(response.data)
}

export async function cancelGoogleDriveAuth(state: string) {
  const response = await http.post<ApiEnvelope<{ cancelled: boolean }>>(
    '/storage-targets/google-drive/cancel',
    { state },
  )
  return unwrap(response.data)
}

export async function completeGoogleDriveAuth(state: string, code: string) {
  const response = await http.post<ApiEnvelope<GoogleDriveCallbackResult>>(
    '/storage-targets/google-drive/complete',
    { state, code },
    { timeout: 30000 },
  )
  return unwrap(response.data)
}

export interface StorageDiskUsage {
  scope?: string
  total?: number
  used?: number
  free?: number
  objects?: number
}

interface TargetCapacity {
  diskUsage?: StorageDiskUsage
  capacityError?: string
}

export interface StorageTargetUsage extends TargetCapacity, StorageAmounts {
  targetId: number
  targetName: string
}

export async function getStorageTargetCapacity(id: number, signal: AbortSignal) {
  const response = await http.get<ApiEnvelope<TargetCapacity>>(`/storage-targets/${id}/capacity`, {
    signal,
  })
  return unwrap(response.data)
}

export async function toggleStorageTargetStar(id: number) {
  const response = await http.put<ApiEnvelope<StorageTargetSummary>>(`/storage-targets/${id}/star`)
  return unwrap(response.data)
}

export async function getStorageTargetUsage(id: number, signal?: AbortSignal) {
  const response = await http.get<ApiEnvelope<StorageTargetUsage>>(`/storage-targets/${id}/usage`, {
    signal,
  })
  return unwrap(response.data)
}

import { http } from './http'

export interface SystemInfo {
  version: string
  mode: string
  startedAt: string
  uptimeSeconds: number
  databasePath: string
  diskTotal: number
  diskFree: number
  diskUsed: number
}

export interface UpdateCheckResult {
  currentVersion: string
  latestVersion: string
  hasUpdate: boolean
  comparable?: boolean
  releaseUrl?: string
  releaseNotes?: string
  publishedAt?: string
  downloadUrl?: string
  dockerImage?: string
  error?: string
}

export async function fetchSystemInfo(signal?: AbortSignal) {
  const response = await http.get<{ code: string; message: string; data: SystemInfo }>(
    '/system/info',
    { signal },
  )
  return response.data.data
}

export async function checkUpdate(signal?: AbortSignal) {
  const response = await http.get<{ code: string; message: string; data: UpdateCheckResult }>(
    '/system/update-check',
    { signal, timeout: 20000 },
  )
  return response.data.data
}

export async function fetchSettings(signal?: AbortSignal) {
  const response = await http.get<{ code: string; message: string; data: Record<string, string> }>(
    '/settings',
    { signal },
  )
  return response.data.data
}

export async function updateSettings(settings: Record<string, string>) {
  const response = await http.put<{ code: string; message: string; data: Record<string, string> }>(
    '/settings',
    settings,
  )
  return response.data.data
}

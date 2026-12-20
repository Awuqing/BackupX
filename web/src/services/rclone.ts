import { http } from './http'

export interface RcloneBackendOption {
  key: string
  label: string
  required: boolean
  isPassword: boolean
  sensitive?: boolean
}

export interface RcloneBackendInfo {
  name: string
  description: string
  options: RcloneBackendOption[]
}

export async function listRcloneBackends(signal?: AbortSignal): Promise<RcloneBackendInfo[]> {
  const { data } = await http.get<{ data: RcloneBackendInfo[] }>(
    '/storage-targets/rclone/backends',
    { signal },
  )
  return data.data.map((item) => ({ ...item, options: item.options ?? [] }))
}

// 内置类型 + 全部 rclone 后端名（sftp, azureblob, dropbox 等）
export type StorageTargetType = string
export type StorageTestStatus = 'unknown' | 'success' | 'failed'
export type StorageFieldType = 'input' | 'password' | 'switch'

export interface StorageAmounts {
  totalSize: number
  recordCount: number
  additionalCount?: number
  replicaCount?: number
  primaryBytes?: number
  additionalBytes?: number
  replicaBytes?: number
}

export interface StorageTargetSummary {
  recorded?: StorageAmounts
  id: number
  name: string
  type: StorageTargetType
  description: string
  enabled: boolean
  starred: boolean
  updatedAt: string
  lastTestedAt?: string
  lastTestStatus: StorageTestStatus
  lastTestMessage?: string
  /** 软配额（字节），0 = 不限制 */
  quotaBytes?: number
}

export type StorageConfig = Record<string, string | number | boolean | null>

export interface StorageTargetDetail extends StorageTargetSummary {
  configVersion?: number
  config: StorageConfig
  maskedFields?: string[]
}

export interface StorageTargetPayload {
  expectedUpdatedAt?: string
  name: string
  type: StorageTargetType
  description: string
  enabled: boolean
  config: StorageConfig
  /** 软配额（字节），0 = 不限制 */
  quotaBytes?: number
}

export interface StorageTestOptions {
  targetId?: number
  saved: boolean
  signal: AbortSignal
}

export type StorageTester = (
  value: StorageTargetPayload,
  options: StorageTestOptions,
) => Promise<StorageConnectionTestResult>

export interface StorageConnectionTestResult {
  success: boolean
  message: string
}

export interface GoogleDriveAuthStartResult {
  authUrl: string
  flowId: string
  expiresAt: string
}

export interface GoogleDriveCallbackResult extends StorageTargetDetail {
  flowId: string
}

export interface StorageTargetFieldConfig {
  key: string
  label: string
  type: StorageFieldType
  required?: boolean
  placeholder?: string
  description?: string
  sensitive?: boolean
}

export interface StorageRemovalPreview {
  id: number
  name: string
  updatedAt: string
  canDelete: boolean
  taskCount: number
  primaryCount: number
  additionalCount: number
  replicaCount: number
  runningCount: number
  detachedCount: number
}

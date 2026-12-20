export interface NodeRemovalPreview {
  id: number
  name: string
  isLocal: boolean
  canDelete: boolean
  taskCount: number
  backupCount: number
  runningCount: number
  restoreCount: number
  commandCount: number
}

export interface NodeSummary {
  id: number
  name: string
  hostname: string
  ipAddress: string
  status: 'online' | 'offline'
  isLocal: boolean
  os: string
  arch: string
  agentVersion: string
  versionStatus?: 'current' | 'outdated' | 'unknown'
  lastSeen: string
  maxConcurrent?: number
  bandwidthLimit?: string
  /** CSV 节点标签；任务的 NodePoolTag 命中这里任一即会被调度到本节点 */
  labels?: string
  createdAt: string
  queue?: NodeQueueSummary
  queueUnavailable?: boolean
  runningTasks?: number
  lastError?: string
  health?: 'healthy' | 'degraded' | 'offline' | 'unknown'
}

export interface NodeQueueSummary {
  pending: number
  dispatched: number
  depth: number
  timeouts: number
  recentFailures?: number
  oldestActiveAt?: string
  oldestActiveAgeSeconds?: number
}

export interface DirEntry {
  name: string
  path: string
  isDir: boolean
  size: number
}

export type InstallMode = 'systemd' | 'docker' | 'foreground'
export type InstallArch = 'amd64' | 'arm64' | 'auto'
export type InstallSource = 'github' | 'ghproxy'

export interface BatchCreateResult {
  id: number
  name: string
}

export interface InstallTokenInput {
  mode: InstallMode
  arch: InstallArch
  agentVersion: string
  downloadSrc: InstallSource
  ttlSeconds: number
  includeEmbedded?: boolean
  agentMasterUrl?: string
  proxyUrl?: string
  caCertFile?: string
}

export interface InstallTokenResult {
  installToken: string
  expiresAt: string
  url: string
  fallbackUrl?: string
  scriptBase64?: string
  composeUrl: string
  fallbackComposeUrl?: string
}

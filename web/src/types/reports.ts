import type { BackupTaskType } from './backup-tasks'

export type ComplianceRisk = 'ok' | 'at_risk' | 'not_applicable'

export interface ComplianceTaskRow {
  taskId: number
  taskName: string
  type: BackupTaskType
  enabled: boolean
  nodeName: string
  nodeId?: number
  nodePoolTag?: string
  cronExpr: string
  encrypted: boolean
  retentionDays: number
  slaHoursRpo: number
  totalRuns: number
  successes: number
  failures: number
  successRate: number
  lastStatus: string
  lastRecordId?: number
  lastSuccessId?: number
  verificationId?: number
  verificationStatus?: 'running' | 'failed' | 'success'
  verificationMode?: 'quick' | 'deep'
  verificationAt?: string
  riskReason?: 'never_succeeded' | 'rpo_exceeded'
  lastRunAt?: string
  lastSuccessAt?: string
  protectedBytes: number
  compliant: boolean
  risk: ComplianceRisk
}

export interface ComplianceSummary {
  totalTasks: number
  enabledTasks: number
  compliantTasks: number
  atRiskTasks: number
  encryptedTasks: number
  overallSuccessRate: number
  totalProtectedBytes: number
}

export interface ComplianceReport {
  generatedAt: string
  rangeDays: number
  summary: ComplianceSummary
  tasks: ComplianceTaskRow[]
}

export interface ReportFilters {
  risk?: ComplianceRisk
  verification?: 'running' | 'failed' | 'success' | 'missing' | 'no_backup'
  q?: string
}

import type { BackupRecordListFilter, RecordPage } from '../types/backup-records'
import type { RestoreRecordSummary } from '../types/restore-records'
import type { VerificationRecordSummary } from '../types/verification-records'
import type { ReplicationRecordSummary } from './replication-records'
import { http, type ApiEnvelope, unwrapApiEnvelope } from './http'

export type OperationKind = 'restore' | 'verify' | 'replication'
export type OperationRecord =
  RestoreRecordSummary | VerificationRecordSummary | ReplicationRecordSummary

export interface OperationQuery extends BackupRecordListFilter {
  kind: OperationKind
  backupRecordId?: number
  nodeId?: number
  destTargetId?: number
  page: number
  pageSize: number
}

export async function getOperationPage({ kind, ...params }: OperationQuery, signal?: AbortSignal) {
  const response = await http.get<ApiEnvelope<RecordPage<OperationRecord>>>(
    '/' + kind + '/records/page',
    { params, signal },
  )
  return unwrapApiEnvelope(response.data)
}

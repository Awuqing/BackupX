import type { BackupTaskPayload } from '../../types/backup-tasks'
import type { StorageTargetSummary } from '../../types/storage-targets'

type Assignment = Pick<BackupTaskPayload, 'storageTargetIds' | 'replicationTargetIds'>

export function unavailableTargets(draft: Assignment, targets: StorageTargetSummary[]) {
  const available = new Set(targets.filter((target) => target.enabled).map((target) => target.id))
  return [...draft.storageTargetIds, ...draft.replicationTargetIds].filter(
    (id) => !available.has(id),
  )
}

export function removeTargets(draft: Assignment, unavailable: number[]) {
  const keep = (id: number) => !unavailable.includes(id)
  const storageTargetIds = draft.storageTargetIds.filter(keep)
  return {
    storageTargetIds,
    storageTargetId: storageTargetIds[0] ?? 0,
    replicationTargetIds: draft.replicationTargetIds.filter(keep),
  }
}

export function writeReplicasDirectly(draft: Assignment) {
  const storageTargetIds = Array.from(
    new Set([...draft.storageTargetIds, ...draft.replicationTargetIds]),
  )
  return { storageTargetIds, storageTargetId: storageTargetIds[0] ?? 0, replicationTargetIds: [] }
}

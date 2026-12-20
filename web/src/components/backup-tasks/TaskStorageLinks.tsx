import { Link } from 'react-router-dom'
import type { BackupTaskSummary } from '../../types/backup-tasks'
import type { StorageTargetSummary } from '../../types/storage-targets'

interface Props {
  task: BackupTaskSummary
  targets?: StorageTargetSummary[]
  replicas?: boolean
}

export function TaskStorageLinks({ task, targets, replicas }: Props) {
  const ids = replicas
    ? task.replicationTargetIds
    : task.storageTargetIds?.length
      ? task.storageTargetIds
      : task.storageTargetId
        ? [task.storageTargetId]
        : []
  if (!ids?.length) return <>{replicas ? '—' : task.storageTargetName || '—'}</>
  return (
    <>
      {ids.map((id, index) => {
        const name = replicas
          ? ''
          : task.storageTargetNames?.[index] || (index === 0 && task.storageTargetName)
        return (
          <Link key={id} className="bx-link" to={'/storage-targets?storageTargetId=' + id}>
            {name || targets?.find((item) => item.id === id)?.name || '#' + id}
          </Link>
        )
      })}
    </>
  )
}

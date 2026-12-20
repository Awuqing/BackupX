import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { RemovalDialog } from '../../components/common/RemovalDialog'
import { deleteStorageTarget, previewStorageRemoval } from '../../services/storage-targets'

interface Props {
  id: number
  onClose: () => void
  onDeleted: () => void
}

async function loadStorage(id: number, signal: AbortSignal) {
  const data = await previewStorageRemoval(id, signal)
  return data?.updatedAt ? data : undefined
}

export function StorageRemovalDialog({ id, onClose, onDeleted }: Props) {
  const { t } = useTranslation()
  return (
    <RemovalDialog
      id={id}
      scope="storageRemoval"
      load={loadStorage}
      onClose={onClose}
      onDeleted={onDeleted}
      onRemove={async (preview) => (await deleteStorageTarget(id, preview.updatedAt)).deleted}
      acknowledge={(preview) =>
        preview.detachedCount > 0 ? t('storageRemoval.reviewed') : undefined
      }
      checks={(preview) => [
        {
          count: preview.taskCount,
          label: t('storageRemoval.tasks'),
          to: '/backup/tasks?storageTargetId=' + id,
        },
        {
          count: preview.primaryCount,
          label: t('storageRemoval.primary'),
          to: '/backup/records?storageTargetId=' + id,
        },
        {
          count: preview.additionalCount,
          label: t('storageRemoval.additional'),
          to: '/backup/records?additionalTargetId=' + id,
        },
        {
          count: preview.replicaCount,
          label: t('storageRemoval.copies'),
          to: '/replication/records?destTargetId=' + id + '&status=success',
        },
        { count: preview.runningCount, label: t('storageRemoval.running') },
      ]}
    >
      {(preview) => (
        <>
          {preview.runningCount > 0 && (
            <div className="bx-remove-running">
              <Link className="bx-link" to="/backup/records?status=running">
                {t('storageRemoval.backup')}
              </Link>
              <Link className="bx-link" to="/replication/records?status=running">
                {t('storageRemoval.replication')}
              </Link>
              <Link className="bx-link" to="/restore/records?status=running">
                {t('storageRemoval.restore')}
              </Link>
            </div>
          )}
          {preview.detachedCount > 0 && (
            <div>
              <Link
                className="bx-link"
                to={'/replication/records?destTargetId=' + id + '&status=success'}
              >
                {t('storageRemoval.history', { count: preview.detachedCount })}
              </Link>
            </div>
          )}
        </>
      )}
    </RemovalDialog>
  )
}

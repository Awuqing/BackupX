import { useTranslation } from 'react-i18next'
import { RemovalDialog } from '../../components/common/RemovalDialog'
import { deleteNode, previewNodeRemoval } from '../../services/nodes'

interface Props {
  id: number
  onClose: () => void
  onDeleted: () => void
}

async function loadNode(id: number, signal: AbortSignal) {
  const data = await previewNodeRemoval(id, signal)
  if (data?.isLocal !== false || !data.name?.trim()) return
  const counts = [
    data.taskCount,
    data.backupCount,
    data.runningCount,
    data.restoreCount,
    data.commandCount,
  ]
  if (!counts.every((count) => Number.isSafeInteger(count) && count >= 0)) return
  if (data.canDelete && counts.some((count) => count > 0)) return
  return data
}

export function NodeRemovalDialog({ id, onClose, onDeleted }: Props) {
  const { t } = useTranslation()
  return (
    <RemovalDialog
      id={id}
      scope="nodeRemoval"
      load={loadNode}
      onClose={onClose}
      onDeleted={onDeleted}
      onRemove={async (preview) => {
        await deleteNode(id, preview.name)
        return true
      }}
      checks={(preview) => [
        {
          count: preview.taskCount,
          label: t('nodeRemoval.tasks'),
          to: '/backup/tasks?nodeId=' + id,
        },
        {
          count: preview.backupCount,
          label: t('nodeRemoval.backups'),
          to: '/backup/records?nodeId=' + id + '&status=success',
        },
        {
          count: preview.runningCount,
          label: t('nodeRemoval.running'),
          to: '/backup/records?nodeId=' + id + '&status=running',
        },
        {
          count: preview.restoreCount,
          label: t('nodeRemoval.restores'),
          to: '/restore/records?nodeId=' + id + '&status=running',
        },
        { count: preview.commandCount, label: t('nodeRemoval.commands') },
      ]}
    >
      {(preview) =>
        preview.backupCount > 0 && <span className="bx-muted">{t('nodeRemoval.history')}</span>
      }
    </RemovalDialog>
  )
}

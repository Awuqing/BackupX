import { useTranslation } from 'react-i18next'
import { getRestoreRecord, streamRestoreRecordLogs } from '../../services/restore-records'
import { OperationLogDrawer } from '../backup-records/OperationLogDrawer'

interface Props {
  visible: boolean
  restoreId?: number
  onCancel: () => void
  onSettled?: () => void
}

export function RestoreRecordLogDrawer({ visible, restoreId, onCancel, onSettled }: Props) {
  const { t } = useTranslation()
  return (
    <OperationLogDrawer
      id={visible ? restoreId : undefined}
      title={t('operations.restoreDetail', { id: restoreId })}
      load={getRestoreRecord}
      subscribe={streamRestoreRecordLogs}
      onCancel={onCancel}
      onSettled={onSettled}
    />
  )
}

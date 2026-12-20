import { useTranslation } from 'react-i18next'
import {
  getVerificationRecord,
  streamVerificationRecordLogs,
} from '../../services/verification-records'
import { OperationLogDrawer } from '../backup-records/OperationLogDrawer'

interface Props {
  visible: boolean
  verifyId?: number
  onCancel: () => void
  onSettled?: () => void
}

export function VerificationRecordLogDrawer({ visible, verifyId, onCancel, onSettled }: Props) {
  const { t } = useTranslation()
  return (
    <OperationLogDrawer
      id={visible ? verifyId : undefined}
      title={t('operations.verifyDetail', { id: verifyId })}
      load={getVerificationRecord}
      subscribe={streamVerificationRecordLogs}
      onCancel={onCancel}
      onSettled={onSettled}
    />
  )
}

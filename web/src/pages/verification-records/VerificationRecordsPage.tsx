import { VerificationRecordLogDrawer } from '../../components/verification-records/VerificationRecordLogDrawer'
import { OperationRecords } from '../backup-records/OperationRecords'

export function VerificationRecordsPage() {
  return (
    <OperationRecords kind="verify">
      {(id, close) => (
        <VerificationRecordLogDrawer key={id} verifyId={id} visible={!!id} onCancel={close} />
      )}
    </OperationRecords>
  )
}

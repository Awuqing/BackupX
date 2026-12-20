import { RestoreRecordLogDrawer } from '../../components/restore-records/RestoreRecordLogDrawer'
import { OperationRecords } from '../backup-records/OperationRecords'

export function RestoreRecordsPage() {
  return (
    <OperationRecords kind="restore">
      {(id, close, refresh) => (
        <RestoreRecordLogDrawer
          key={id}
          restoreId={id}
          visible={!!id}
          onCancel={close}
          onSettled={refresh}
        />
      )}
    </OperationRecords>
  )
}

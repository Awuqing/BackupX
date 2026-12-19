import { OperationRecords } from '../backup-records/OperationRecords'
import { ReplicationDetailDrawer } from './ReplicationDetailDrawer'

export function ReplicationRecordsPage() {
  return (
    <OperationRecords kind="replication">
      {(id, close, refresh) =>
        id ? (
          <ReplicationDetailDrawer key={id} id={id} onCancel={close} onSettled={refresh} />
        ) : null
      }
    </OperationRecords>
  )
}

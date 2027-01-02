import { Tag } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import type { BackupRecordSummary } from '../../types/backup-records'

const states = {
  success: { color: 'green', label: 'records.statusSuccess' },
  failed: { color: 'red', label: 'records.statusFailed' },
  running: { color: 'arcoblue', label: 'records.statusRunning' },
  deleting: { color: 'orange', label: 'records.statusDeleting' },
}

type StatusProps = Pick<BackupRecordSummary, 'status' | 'uploadedTargets' | 'failedTargets'>

export function partialWrite({ status, uploadedTargets, failedTargets }: StatusProps) {
  if (status !== 'success' || !uploadedTargets || !failedTargets) return
  return { written: uploadedTargets, failed: failedTargets, total: uploadedTargets + failedTargets }
}

export function RecordStatus(props: StatusProps) {
  const { t } = useTranslation()
  const partial = partialWrite(props)
  if (partial)
    return (
      <Tag size="small" color="orange">
        {t('records.partialWrite', partial)}
      </Tag>
    )
  const { status } = props
  const state = states[status]
  return state ? (
    <Tag size="small" color={state.color}>
      {t(state.label)}
    </Tag>
  ) : (
    <span>{status || '—'}</span>
  )
}

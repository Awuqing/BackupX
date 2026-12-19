import { Tag } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import type { BackupRecordStatus } from '../../types/backup-records'

const states = {
  success: { color: 'green', label: 'records.statusSuccess' },
  failed: { color: 'red', label: 'records.statusFailed' },
  running: { color: 'arcoblue', label: 'records.statusRunning' },
}

export function RecordStatus({ status }: { status: BackupRecordStatus }) {
  const { t } = useTranslation()
  const state = states[status]
  return state ? (
    <Tag size="small" color={state.color}>
      {t(state.label)}
    </Tag>
  ) : (
    <span>{status || '—'}</span>
  )
}

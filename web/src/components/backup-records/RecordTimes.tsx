import { useTranslation } from 'react-i18next'
import type { BackupRecordSummary } from '../../types/backup-records'
import { formatUtcTime } from '../../utils/format'

type Timing = Pick<BackupRecordSummary, 'startedAt' | 'completedAt' | 'durationSeconds'>
export function RecordTimes({ record }: { record: Timing }) {
  const { t } = useTranslation()
  return (
    <div className="bx-stack">
      <span className="bx-mobile-label">{t('records.time')}</span>
      <time dateTime={record.startedAt}>{formatUtcTime(record.startedAt)}</time>
      <time className="bx-muted" dateTime={record.completedAt}>
        {formatUtcTime(record.completedAt)}
      </time>
      <span className="bx-muted">{t('records.seconds', { count: record.durationSeconds })}</span>
    </div>
  )
}

import { useTranslation } from 'react-i18next'
import type { BackupRecordSummary } from '../../types/backup-records'
import { formatDuration, formatUtcTime } from '../../utils/format'

export type RecordTiming = Pick<
  BackupRecordSummary,
  'status' | 'startedAt' | 'completedAt' | 'durationSeconds'
>

// 复用列表和详情的轮询。执行中只显示估算值，结束后始终使用服务端写入的耗时。
export function RecordDuration({ record }: { record: RecordTiming }) {
  const { t, i18n } = useTranslation()
  if (record.status === 'running') {
    const elapsed = (Date.now() - Date.parse(record.startedAt)) / 1000
    if (!Number.isFinite(elapsed) || elapsed < 0) return <>—</>
    return <>{t('records.elapsed', { duration: formatDuration(elapsed, i18n.language) })}</>
  }
  if (!record.completedAt && !record.durationSeconds) return <>—</>
  return <>{formatDuration(record.durationSeconds, i18n.language)}</>
}

export function RecordTimes({ record }: { record: RecordTiming }) {
  const { t } = useTranslation()
  return (
    <div className="bx-stack">
      <span className="bx-mobile-label">{t('records.time')}</span>
      <time dateTime={record.startedAt}>{formatUtcTime(record.startedAt)}</time>
      <time className="bx-muted" dateTime={record.completedAt}>
        {formatUtcTime(record.completedAt)}
      </time>
      <span className="bx-muted">
        <RecordDuration record={record} />
      </span>
    </div>
  )
}

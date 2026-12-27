import { Alert, Button, Select, Spin } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { IconCheckCircle, IconLock } from '../../components/icons'
import type { FilePoint } from '../../types/file-recovery'
import { formatUtcTime, formatBytes } from '../../utils/format'
import type { useRecoveryPages } from './useRecoveryPages'
import './points.css'

interface Props {
  points: ReturnType<typeof useRecoveryPages<FilePoint>>
  recordId?: number
  current?: FilePoint
  onOpen: (id: number) => void
}

export function RecoveryPoints({ points, recordId, current, onOpen }: Props) {
  const { t } = useTranslation()
  const { items, loading, error, hasMore, loadMore } = points
  const list =
    current && !items.some((point) => point.id === current.id) ? [current, ...items] : items
  return (
    <aside className="bx-file-points" aria-label={t('recovery.points')}>
      <div className="bx-point-title">
        <span>{t('recovery.points')}</span>
        <span className="bx-muted">UTC</span>
      </div>
      <div className="bx-point-compact">
        <Select
          value={recordId}
          showSearch
          aria-label={t('recovery.points')}
          onChange={onOpen}
          placeholder={t('recovery.points')}
          loading={loading}
          options={list.map((point) => ({
            value: point.id,
            label:
              '#' +
              point.id +
              ' · ' +
              formatUtcTime(point.startedAt) +
              ' · ' +
              t('records.' + point.backupKind),
          }))}
        />
      </div>
      <div className="bx-point-options" role="group" aria-label={t('recovery.points')}>
        {list.map((point) => (
          <button
            className="bx-point-choice"
            type="button"
            key={point.id}
            aria-pressed={point.id === recordId}
            disabled={point.id === recordId}
            aria-label={t('recovery.versionLabel', {
              id: point.id,
              time: formatUtcTime(point.startedAt),
            })}
            onClick={() => onOpen(point.id)}
          >
            <span className="bx-point-stamp">
              <time dateTime={point.startedAt}>{formatUtcTime(point.startedAt)}</time>
              {point.id === recordId && <IconCheckCircle />}
            </span>
            <span className="bx-point-meta">
              <span>#{point.id}</span>
              <span>{t('records.' + point.backupKind)}</span>
              <span>{formatBytes(point.fileSize)}</span>
              {point.locked && <IconLock aria-label={t('records.locked')} />}
            </span>
            {!point.hasManifest && <span className="bx-muted">{t('recovery.unknown')}</span>}
          </button>
        ))}
      </div>
      {error && (
        <Alert
          type="error"
          content={error}
          action={<Button onClick={loadMore}>{t('common.retry')}</Button>}
        />
      )}
      {loading && (
        <div className="bx-point-loading">
          <Spin />
        </div>
      )}
      {hasMore && !loading && !error && (
        <Button type="text" onClick={loadMore}>
          {t('recovery.older')}
        </Button>
      )}
    </aside>
  )
}

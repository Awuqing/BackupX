import { Progress, Tag } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { formatBytes } from '../../utils/format'
import { capacity } from './capacity'
import type { TargetUsage } from './useTargetInventory'

interface Props {
  usage: TargetUsage
  enabled: boolean
  quota?: number
  retry: () => void
}

export function StorageCapacity({ usage, enabled, quota, retry }: Props) {
  const { t } = useTranslation()
  if (!enabled && !usage) return <span className="bx-muted">{t('storage.skipUsage')}</span>
  if (usage === undefined) return <span className="bx-muted">{t('storage.usageLoading')}</span>
  const { physical, rate, used, total, diskWarning, quotaWarning, unavailable } = capacity(
    usage,
    quota,
  )
  const label = physical
    ? usage?.diskUsage?.scope === 'minio_cluster'
      ? 'storage.minio'
      : 'storage.disk'
    : 'storage.quota'
  const percent = rate == null ? null : Math.round(rate * 100)
  const color =
    rate != null && rate >= 0.85 ? '#cc443b' : rate != null && rate >= 0.7 ? '#c46f10' : '#306be5'
  const breakdown =
    usage && (usage.additionalCount || usage.replicaCount)
      ? [
          usage.recordCount > 0 &&
            t('storage.primarySize', { size: formatBytes(usage.primaryBytes) }),
          !!usage.additionalCount &&
            t('storage.additionalSize', { size: formatBytes(usage.additionalBytes) }),
          !!usage.replicaCount &&
            t('storage.replicaSize', { size: formatBytes(usage.replicaBytes) }),
        ]
          .filter(Boolean)
          .join(' · ')
      : ''
  return (
    <div className="bx-stack bx-capacity">
      {percent != null && (
        <>
          <div className="bx-actions">
            <span>
              {t(label)} {percent}%
            </span>
            {diskWarning && (
              <Tag size="small" color="red">
                {t('storage.diskAlert')}
              </Tag>
            )}
            {quotaWarning && (
              <Tag size="small" color="orange">
                {t('storage.quotaAlert')}
              </Tag>
            )}
          </div>
          <Progress percent={Math.min(100, percent)} color={color} size="small" showText={false} />
          <span className="bx-muted">
            {formatBytes(used)} / {formatBytes(total)}
            {physical &&
              usage?.diskUsage?.free != null &&
              usage.diskUsage.free >= 0 &&
              ' · ' + t('storage.free', { size: formatBytes(usage.diskUsage.free) })}
          </span>
          {!physical && <span className="bx-muted">{t('storage.quotaNote')}</span>}
        </>
      )}
      {usage && (rate == null || physical) && (
        <span>
          {physical && quota && quota > 0
            ? t('storage.quotaAmount', {
                size: formatBytes(usage.totalSize),
                quota: formatBytes(quota),
              })
            : t('storage.recorded', { size: formatBytes(usage.totalSize) })}
        </span>
      )}
      {breakdown && <span className="bx-muted">{breakdown}</span>}
      {!enabled && <span className="bx-muted">{t('storage.skipUsage')}</span>}
      {enabled && usage && rate == null && !unavailable && !usage.capacityPending && (
        <span className="bx-muted">{t('storage.noTotal')}</span>
      )}
      {usage?.capacityPending && (
        <span className="bx-muted" role="status">
          {t('storage.usageLoading')}
        </span>
      )}
      {unavailable && (
        <>
          <span role="status" className="bx-target-warning">
            {usage?.capacityError || t('storage.fetchFailed')}
          </span>
          <button className="bx-link" type="button" onClick={retry}>
            {t('storage.retry')}
          </button>
        </>
      )}
    </div>
  )
}

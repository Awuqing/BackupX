import { Alert, Button, Drawer, Spin } from '@arco-design/web-react'
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import type { BackupRecordSummary } from '../../types/backup-records'
import { formatUtcTime } from '../../utils/format'
import { IconRefresh } from '../icons'
import { RecordStatus } from './RecordStatus'
import { RecordDuration, type RecordTiming } from './RecordTimes'
import '../common/detail-drawer.css'

interface Props {
  title: string
  visible: boolean
  width?: number
  detail: {
    record?: Pick<
      BackupRecordSummary,
      'status' | 'errorMessage' | 'uploadedTargets' | 'failedTargets'
    >
    loading: boolean
    error: string
    refresh: () => void
  }
  badges?: ReactNode
  children: ReactNode
  onCancel: () => void
}

export function RecordDrawer({
  title,
  visible,
  width = 680,
  detail,
  badges,
  children,
  onCancel,
}: Props) {
  const { t } = useTranslation()
  const { record, loading, error, refresh } = detail
  return (
    <Drawer
      className="bx-detail-drawer"
      width={'min(' + width + 'px, 100vw)'}
      visible={visible}
      unmountOnExit
      onCancel={onCancel}
      title={title}
      footer={null}
    >
      {error && (
        <Alert
          type="error"
          content={error}
          action={<Button onClick={refresh}>{t('common.retry')}</Button>}
        />
      )}
      {loading && !record && <Spin tip={t('common.loading')} />}
      {record && (
        <>
          <div className="bx-panel-heading bx-detail-status">
            <div className="bx-actions">
              <RecordStatus {...record} />
              {badges}
              {record.status === 'running' && (
                <span className="bx-muted">{t('operations.refreshHint')}</span>
              )}
            </div>
            <Button size="small" loading={loading} onClick={refresh} icon={<IconRefresh />}>
              {t('common.refresh')}
            </Button>
          </div>
          {record.errorMessage && <Alert type="error" content={record.errorMessage} />}
          {children}
        </>
      )}
    </Drawer>
  )
}

export function RecordTimingFields({ record }: { record: RecordTiming }) {
  const { t } = useTranslation()
  return (
    <>
      <dt>{t('operations.startedUtc')}</dt>
      <dd>
        <time dateTime={record.startedAt}>{formatUtcTime(record.startedAt)}</time>
      </dd>
      <dt>{t('operations.completedUtc')}</dt>
      <dd>
        <time dateTime={record.completedAt}>{formatUtcTime(record.completedAt)}</time>
      </dd>
      <dt>{t('records.duration')}</dt>
      <dd>
        <RecordDuration record={record} />
      </dd>
    </>
  )
}

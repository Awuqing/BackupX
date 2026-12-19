import { Alert, Tag } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import type { TaskTemplateDetail } from '../../services/task-templates'
import type { StorageTargetSummary } from '../../types/storage-targets'
import {
  getBackupTaskTypeLabel,
  isDatabaseBackupTask,
} from '../../components/backup-tasks/field-config'
import { defaultSource, wholeInstance } from './template-rows'

export function TemplatePreview({
  detail,
  targets,
}: {
  detail: TaskTemplateDetail
  targets: StorageTargetSummary[]
}) {
  const { t } = useTranslation()
  const { payload } = detail
  const ids = payload.storageTargetIds?.length
    ? payload.storageTargetIds
    : [payload.storageTargetId]
  const copies = payload.replicationTargetIds ?? []
  const nameOf = (id: number) => targets.find((target) => target.id === id)?.name ?? '#' + id
  const unavailable = [...ids, ...copies].filter(
    (id) => !targets.find((target) => target.id === id)?.enabled,
  )
  const db = isDatabaseBackupTask(payload.type)
  const schedule =
    payload.cronExpr ||
    (payload.dependsOnTaskIds?.length ? t('backup.onSuccess') : t('backup.manual'))
  return (
    <>
      <section className="bx-template-preview">
        <div className="bx-actions">
          <span>{detail.name}</span>
          <Tag size="small">
            {payload.type === 'file' ? t('backup.typeFile') : getBackupTaskTypeLabel(payload.type)}
          </Tag>
          <Tag color={payload.enabled ? 'green' : 'gray'} size="small">
            {t(payload.enabled ? 'template.active' : 'template.paused')}
          </Tag>
        </div>
        <dl>
          <dt>{t('backup.source')}</dt>
          <dd>
            {defaultSource(payload)}
            {db && ' · ' + (wholeInstance(payload) ? t('template.instance') : payload.dbName)}
          </dd>
          <dt>{t('backup.storageTarget')}</dt>
          <dd>{ids.map(nameOf).join(', ')}</dd>
          {copies.length > 0 && (
            <>
              <dt>{t('backup.replicas')}</dt>
              <dd>{copies.map(nameOf).join(', ')}</dd>
            </>
          )}
          <dt>{t('backup.cronExpr')}</dt>
          <dd>{schedule}</dd>
          {payload.verifyEnabled && (
            <>
              <dt>{t('backup.verify')}</dt>
              <dd>
                {payload.verifyCronExpr} ·{' '}
                {t(payload.verifyMode === 'deep' ? 'operations.deep' : 'operations.quick')}
              </dd>
            </>
          )}
        </dl>
        <div className="bx-muted">
          {t('template.defaults')}
          {payload.type === 'file' ? ' ' + t('template.replaceRoots') : ''}
          {db && detail.maskedFields?.includes('dbPassword') ? ' ' + t('template.credentials') : ''}
        </div>
      </section>
      {unavailable.length > 0 && (
        <Alert
          type="warning"
          content={t('template.unavailable', { names: unavailable.map(nameOf).join(', ') })}
        />
      )}
    </>
  )
}

import { useTranslation } from 'react-i18next'
import type { BackupRecordDetail } from '../../types/backup-records'
import { getBackupTaskTypeLabel } from '../backup-tasks/field-config'

const hanaLabels = {
  full: 'taskForm.hanaFull',
  log: 'taskForm.hanaLog',
  incremental: 'taskForm.hanaIncremental',
  differential: 'taskForm.hanaDifferential',
}

export function BackupSourceFields({
  record,
  displayedType,
}: {
  record: BackupRecordDetail
  displayedType?: string
}) {
  const { t } = useTranslation()
  const source = record.source
  if (!source || record.sourceInvalid) {
    return (
      <>
        <dt>{t('archiveSource.label')}</dt>
        <dd className="bx-muted">
          {t(record.sourceInvalid ? 'archiveSource.invalid' : 'archiveSource.legacy')}
        </dd>
      </>
    )
  }

  const paths = source.sourcePaths ?? []
  const showType =
    source.type !== displayedType ||
    !!source.hanaKind ||
    (!paths.length && !source.dbName && !source.dbPath)
  return (
    <>
      <dt>{t('archiveSource.label')}</dt>
      <dd>
        {showType && getBackupTaskTypeLabel(source.type, t)}
        {source.hanaKind && ' · ' + t(hanaLabels[source.hanaKind])}
        {source.dbName && <div>{source.dbName}</div>}
        {source.dbPath && <div>{source.dbPath}</div>}
        {paths.length === 1 && <div>{paths[0]}</div>}
        {paths.length > 1 && (
          <details>
            <summary className="bx-link">
              {t('archiveSource.paths', { count: paths.length })}
            </summary>
            {paths.map((name, index) => (
              <div key={index}>{name}</div>
            ))}
          </details>
        )}
      </dd>
    </>
  )
}

import { Alert, Button, Modal } from '@arco-design/web-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router-dom'
import { useLiveQuery } from '../../hooks/useLiveQuery'
import { backupEvents, replicationEvents } from '../../hooks/useEventRefresh'
import { listArchiveConflicts } from '../../services/backup-records'
import { changeRecordFilter } from './record-filters'
import './archive-conflicts.css'

const events = new Set([...backupEvents, ...replicationEvents])
interface Props {
  taskId?: number
  page: number
  onPage: (page?: number) => void
}

export function ArchiveConflictsDialog({ taskId, page, onPage }: Props) {
  const { t } = useTranslation()
  const [params] = useSearchParams()
  const query = useMemo(() => ({ taskId, page, pageSize: 10 }), [taskId, page])
  const { result, loading, error, refresh } = useLiveQuery(
    query,
    listArchiveConflicts,
    events,
    t('archiveConflicts.failed'),
  )
  const close = () => onPage()
  return (
    <Modal
      visible
      title={t('archiveConflicts.title')}
      onCancel={close}
      style={{ width: 'min(630px, calc(100vw - 24px))' }}
      footer={
        <div className="bx-archive-controls">
          <Button loading={loading} onClick={refresh}>
            {t(error ? 'common.retry' : 'common.refresh')}
          </Button>
          <Button type="primary" onClick={close}>
            {t('archiveConflicts.close')}
          </Button>
        </div>
      }
    >
      <div className="bx-archive-review" aria-busy={loading}>
        <div className="bx-stack">
          <span>
            {taskId ? t('archiveConflicts.scopeTask', { id: taskId }) : t('archiveConflicts.scope')}
          </span>
          <span className="bx-muted">{t('archiveConflicts.hint')}</span>
        </div>
        {!result && loading && <span role="status">{t('archiveConflicts.checking')}</span>}
        {error && <span role="alert">{error}</span>}
        {result && result.total === 0 && (
          <Alert type="success" content={t('archiveConflicts.clear')} />
        )}
        {result && result.total > 0 && (
          <>
            <Alert type="warning" content={t('archiveConflicts.warning')} />
            <div className="bx-archive-controls">
              <span role="status">{t('archiveConflicts.count', { total: result.total })}</span>
              {result.total > result.pageSize && (
                <>
                  <Button
                    size="small"
                    disabled={result.page <= 1 || loading}
                    onClick={() => onPage(result.page - 1)}
                  >
                    {t('archiveConflicts.prev')}
                  </Button>
                  <span>
                    {t('archiveConflicts.page', {
                      page: result.page,
                      pages: Math.ceil(result.total / result.pageSize),
                    })}
                  </span>
                  <Button
                    size="small"
                    disabled={result.page * result.pageSize >= result.total || loading}
                    onClick={() => onPage(result.page + 1)}
                  >
                    {t('archiveConflicts.next')}
                  </Button>
                </>
              )}
            </div>
            <ul>
              {result.items.map((item) => (
                <li key={[item.recordId, item.targetId, item.otherId, item.replica].join('-')}>
                  <Link
                    className="bx-link"
                    to={
                      item.replica
                        ? '/replication/records?backupRecordId=' +
                          item.recordId +
                          '&destTargetId=' +
                          item.targetId
                        : {
                            search: changeRecordFilter(params, {
                              recordId: item.recordId,
                              conflicts: undefined,
                            }).toString(),
                          }
                    }
                  >
                    {t(item.replica ? 'archiveConflicts.replica' : 'archiveConflicts.direct', {
                      id: item.recordId,
                    })}
                  </Link>
                  <span>{t('archiveConflicts.target', { id: item.targetId })}</span>
                  <span className="bx-muted">
                    {item.recordId === item.otherId
                      ? t('archiveConflicts.same')
                      : t('archiveConflicts.other', { id: item.otherId })}
                  </span>
                </li>
              ))}
            </ul>
          </>
        )}
      </div>
    </Modal>
  )
}

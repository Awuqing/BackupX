import { Alert, Button, Empty, Modal, Select, Spin } from '@arco-design/web-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { PageHeading } from '../../components/common/PageHeading'
import { IconRefresh, IconSearch } from '../../components/icons'
import { RestoreConfirmModal } from '../../components/restore-records/RestoreConfirmModal'
import { useRestoreFlow } from '../../components/restore-records/useRestoreFlow'
import { useAuthStore } from '../../stores/auth'
import type { BackupTaskSummary } from '../../types/backup-tasks'
import type { FileHistoryQuery, FilePoint } from '../../types/file-recovery'
import { formatUtcTime } from '../../utils/format'
import { canWrite } from '../../utils/permissions'
import { CatalogResults } from './CatalogResults'
import { CatalogTools } from './CatalogTools'
import { FileHistoryDrawer } from './FileHistoryDrawer'
import { RecoveryPoints } from './RecoveryPoints'
import { useFileCatalog, type Destination } from './useFileCatalog'
import type { useRecoveryPages } from './useRecoveryPages'

interface BrowserProps {
  taskId: number
  tasks: BackupTaskSummary[]
  onRefreshTasks: () => void
  points: ReturnType<typeof useRecoveryPages<FilePoint>>
  recordId: number
  landing?: Destination
  onNavigate: (to: Destination) => void
}

export function RecoveryBrowser({
  taskId,
  tasks,
  recordId,
  points,
  landing,
  onNavigate,
  onRefreshTasks,
}: BrowserProps) {
  const { t } = useTranslation()
  const writable = useAuthStore((state) => canWrite(state.user))
  const catalog = useFileCatalog(taskId, recordId, landing)
  const { page, query, loading, refresh, selected, change, directory } = catalog
  const [showSource, setShowSource] = useState(false)
  const [history, setHistory] = useState<FileHistoryQuery>()
  const [pending, setPending] = useState<Destination>()
  const point = page?.point ?? points.items.find((p) => p.id === recordId)
  const restore = useRestoreFlow({ recordId, taskId, enabled: !!recordId && writable })
  const busy = restore.loading || restore.preparing
  function jump(to: Destination) {
    if (busy) return
    setHistory(undefined)
    if (to.taskId === taskId && to.recordId === recordId) {
      catalog.locate(to)
    } else if (selected.size) setPending(to)
    else onNavigate(to)
  }

  return (
    <div className="bx-page bx-file-recovery">
      <PageHeading
        title={t('menu.fileRecovery')}
        description={<span className="bx-recovery-wide">{t('recovery.intro')}</span>}
      >
        <Button
          type="primary"
          icon={<IconSearch />}
          onClick={() => setHistory({ taskId, keyword: query.keyword })}
        >
          {t('recovery.across')}
        </Button>
        <Button
          icon={<IconRefresh />}
          aria-label={t('recovery.refresh')}
          loading={points.loading}
          disabled={busy}
          onClick={() => {
            points.refresh()
            onRefreshTasks()
            refresh()
          }}
        >
          <span className="bx-recovery-wide">{t('common.refresh')}</span>
        </Button>
      </PageHeading>
      <section className="bx-panel">
        <div className="bx-recovery-top">
          <div className="bx-recovery-task">
            <span>{t('recovery.task')}</span>
            <Select
              value={taskId}
              showSearch
              disabled={busy}
              aria-label={t('recovery.task')}
              options={tasks.map((t) => ({ label: t.name, value: t.id }))}
              onChange={(id) => jump({ taskId: id })}
            />
          </div>
          {!!recordId && (
            <div className="bx-recovery-origin">
              {!!page?.sourcePaths?.length && (
                <button
                  className="bx-link bx-recovery-source-toggle"
                  type="button"
                  aria-expanded={showSource}
                  aria-controls="bx-file-source"
                  onClick={() => setShowSource((value) => !value)}
                >
                  {t('recovery.origin')}
                </button>
              )}
              <span className="bx-recovery-point-note">#{recordId}</span>
              {point && (
                <span className="bx-recovery-point-note">
                  {t('records.' + point.backupKind)} · {formatUtcTime(point.startedAt)} UTC
                </span>
              )}
              {!writable && <span className="bx-muted">{t('recovery.readOnly')}</span>}
              <Link className="bx-link" to={'/backup/records?recordId=' + recordId}>
                {t('recovery.openRecord')}
              </Link>
            </div>
          )}
        </div>
        <div className="bx-recovery-layout">
          <RecoveryPoints
            points={points}
            current={point}
            recordId={recordId}
            onOpen={(id) => jump({ taskId, recordId: id })}
          />
          <div className="bx-file-browser" aria-busy={loading}>
            {!recordId ? (
              <div className="bx-recovery-empty">
                {points.loading ? (
                  <Spin tip={t('common.loading')} />
                ) : (
                  !points.error && (
                    <>
                      <Empty description={t('recovery.noPoints')} />
                      <Link className="bx-link" to={'/backup/tasks?taskId=' + taskId}>
                        {t('menu.backupTasks')}
                      </Link>
                    </>
                  )
                )}
              </div>
            ) : (
              <>
                {!!page?.sourcePaths?.length && (
                  <div className="bx-file-source" id="bx-file-source" data-expanded={showSource}>
                    <span>
                      {page.point.nodeId
                        ? t('recovery.node', { id: page.point.nodeId })
                        : t('backup.local')}
                    </span>
                    {page.sourcePaths.map((path) => (
                      <bdi key={path}>{path}</bdi>
                    ))}
                  </div>
                )}
                {page && !page.nodeLocal && <Alert type="info" content={t('recovery.remote')} />}
                {page && !page.sourcePaths?.length && (
                  <Alert type="info" content={t('recovery.noOrigin')} />
                )}
                <CatalogTools
                  query={query}
                  points={points.items}
                  page={page}
                  onChange={change}
                  onDirectory={directory}
                />
                <CatalogResults
                  catalog={catalog}
                  point={point}
                  writable={writable}
                  busy={busy}
                  preparing={restore.preparing}
                  onRestore={(paths) => void restore.open(paths)}
                  onJump={jump}
                  onHistory={setHistory}
                />
              </>
            )}
          </div>
        </div>
      </section>
      {pending && (
        <Modal
          visible
          title={t('recovery.discardTitle')}
          okText={t('recovery.discard')}
          cancelText={t('common.cancel')}
          style={{ width: 'min(400px, calc(100vw - 24px))' }}
          onCancel={() => setPending(undefined)}
          onOk={() => {
            setPending(undefined)
            catalog.clear()
            onNavigate(pending)
          }}
        >
          {t('recovery.discardMessage', { count: selected.size })}
        </Modal>
      )}
      {history && (
        <FileHistoryDrawer
          query={history}
          onClose={() => setHistory(undefined)}
          onOpen={(id, target) => jump({ taskId, recordId: id, ...target })}
        />
      )}
      {restore.dialog && <RestoreConfirmModal {...restore.dialog} preferNewDirectory />}
    </div>
  )
}

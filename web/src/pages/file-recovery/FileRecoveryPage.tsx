import { Alert, Button, Empty, Modal, Select, Spin } from '@arco-design/web-react'
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useSearchParams } from 'react-router-dom'
import { PageHeading } from '../../components/common/PageHeading'
import { IconRefresh, IconSearch } from '../../components/icons'
import { RestoreConfirmModal } from '../../components/restore-records/RestoreConfirmModal'
import { useRestoreFlow } from '../../components/restore-records/useRestoreFlow'
import { useLiveQuery } from '../../hooks/useLiveQuery'
import { listBackupTasks } from '../../services/backup-tasks'
import { browseFiles, listFilePoints } from '../../services/file-recovery'
import { useAuthStore } from '../../stores/auth'
import type { BackupTaskSummary } from '../../types/backup-tasks'
import type { FileHistoryQuery, FilePoint, FileQuery } from '../../types/file-recovery'
import { formatUtcTime } from '../../utils/format'
import { canWrite } from '../../utils/permissions'
import { positiveId } from '../backup-records/record-filters'
import { CatalogPagination } from './CatalogPagination'
import { CatalogTable } from './CatalogTable'
import { CatalogTools } from './CatalogTools'
import { FileHistoryDrawer } from './FileHistoryDrawer'
import { RecoveryPoints } from './RecoveryPoints'
import { RecoverySelection } from './RecoverySelection'
import { parentPath, selectionSummary, toggleSelection, type Selection } from './selection'
import { useRecoveryPages } from './useRecoveryPages'
import './recovery.css'

const noEvents = new Set<string>()
const loadTasks = async (_: null, signal: AbortSignal) =>
  (await listBackupTasks(signal))
    .filter((task) => task.type === 'file')
    .sort((a, b) => (b.lastRunAt ?? '').localeCompare(a.lastRunAt ?? ''))
const loadCatalog = (query: FileQuery, signal: AbortSignal) =>
  query.recordId ? browseFiles(query, signal) : Promise.resolve(undefined)

export default function FileRecoveryPage() {
  const { t } = useTranslation()
  const [params] = useSearchParams()
  const {
    result: tasks,
    error,
    refresh,
  } = useLiveQuery(null, loadTasks, noEvents, t('records.loadTaskError'))
  const taskId = positiveId(params.get('taskId'))
  const requested = positiveId(params.get('recordId'))
  const active = taskId ? tasks?.find((task) => task.id === taskId) : tasks?.[0]
  const invalid =
    (params.has('taskId') && !taskId) ||
    (params.has('recordId') && (!taskId || !requested)) ||
    (taskId && tasks && !active)
  if (tasks && active && !invalid) {
    return (
      <TaskRecovery
        key={active.id}
        task={active}
        tasks={tasks}
        requested={requested}
        onRefreshTasks={refresh}
      />
    )
  }
  return (
    <div className="bx-page">
      <PageHeading title={t('menu.fileRecovery')}>
        <Button onClick={refresh}>{t('common.refresh')}</Button>
      </PageHeading>
      {error ? (
        <Alert type="error" content={error} />
      ) : invalid ? (
        <Alert
          type="warning"
          content={t('recovery.invalid')}
          action={
            <Link className="bx-link" to="/restore/files" replace>
              {t('recovery.reset')}
            </Link>
          }
        />
      ) : !tasks ? (
        <Spin tip={t('common.loading')} />
      ) : (
        <Empty
          description={
            <div className="bx-recovery-empty">
              {t('recovery.noTasks')}
              <Link className="bx-link" to="/backup/tasks">
                {t('menu.backupTasks')}
              </Link>
            </div>
          }
        />
      )}
    </div>
  )
}

interface TaskProps {
  task: BackupTaskSummary
  tasks: BackupTaskSummary[]
  requested?: number
  onRefreshTasks: () => void
}

interface Destination {
  taskId: number
  recordId?: number
  keyword?: string
  path?: string
}

function locationQuery(destination?: Destination) {
  const path = destination?.path
  if (path)
    return {
      directory: parentPath(path),
      keyword: path.slice(path.lastIndexOf('/') + 1),
      exactName: true,
    }
  return { directory: '', keyword: destination?.keyword ?? '', exactName: false }
}

function TaskRecovery({ task, tasks, requested, onRefreshTasks }: TaskProps) {
  const [, setParams] = useSearchParams()
  const load = useCallback(
    (before: number | undefined, signal: AbortSignal) => listFilePoints(task.id, before, signal),
    [task.id],
  )
  const points = useRecoveryPages(load)
  const [landing, setLanding] = useState<Destination>()
  const recordId = requested ?? points.items[0]?.id
  // 首次进入后固定版本。列表刷新、新备份或保留策略清理都不能偷偷更换恢复来源。
  useEffect(() => {
    if (!requested && recordId)
      setParams({ taskId: String(task.id), recordId: String(recordId) }, { replace: true })
  }, [requested, recordId, task.id, setParams])
  function navigate(to: Destination) {
    setLanding(to)
    const next = new URLSearchParams({ taskId: String(to.taskId) })
    if (to.recordId) next.set('recordId', String(to.recordId))
    setParams(next)
  }
  return (
    <RecoveryBrowser
      key={recordId ?? 0}
      task={task}
      tasks={tasks}
      recordId={recordId ?? 0}
      points={points}
      onNavigate={navigate}
      landing={landing?.recordId === recordId ? landing : undefined}
      onRefreshTasks={onRefreshTasks}
    />
  )
}

interface BrowserProps extends TaskProps {
  points: ReturnType<typeof useRecoveryPages<FilePoint>>
  recordId: number
  landing?: Destination
  onNavigate: (to: Destination) => void
}

function RecoveryBrowser({
  task,
  tasks,
  recordId,
  points,
  landing,
  onNavigate,
  onRefreshTasks,
}: BrowserProps) {
  const { t } = useTranslation()
  const taskId = task.id
  const writable = useAuthStore((state) => canWrite(state.user))
  const [request, setQuery] = useState<FileQuery>({
    taskId,
    recordId,
    ...locationQuery(landing),
    openSingleRoot: !landing?.keyword && !landing?.path,
    kind: '',
    order: 'path',
    change: '',
    page: 1,
    pageSize: 20,
  })
  const [selected, setSelected] = useState<Selection>(() => new Map())
  const [showSource, setShowSource] = useState(false)
  const [history, setHistory] = useState<FileHistoryQuery>()
  const [pending, setPending] = useState<Destination>()
  const {
    result: page,
    loading,
    error,
    refresh,
  } = useLiveQuery(request, loadCatalog, noEvents, t('contents.loadFailed'))
  const query =
    request.openSingleRoot && page ? { ...request, directory: page.directory.path } : request
  const point = page?.point ?? points.items.find((p) => p.id === recordId)
  const selectable = writable && !!page?.nodeLocal
  const restore = useRestoreFlow({ recordId, taskId, enabled: !!recordId && writable })
  const busy = restore.loading || restore.preparing
  const summary = useMemo(() => selectionSummary(selected), [selected])
  const results = useRef<HTMLDivElement>(null)
  const moveToResults = useRef(false)
  useLayoutEffect(() => {
    if (!moveToResults.current || (!page && !error)) return
    moveToResults.current = false
    const target = results.current
    if (!target) return
    target.focus({ preventScroll: true })
    // scrollIntoView 还会滚动外层布局，手机上可能把顶栏推离屏幕。
    const viewport = target.closest('main')
    viewport?.scrollBy?.({
      top: target.getBoundingClientRect().top - viewport.getBoundingClientRect().top,
    })
  }, [page, error])

  function change(filter: Partial<FileQuery>) {
    setQuery((prev) => ({
      ...prev,
      directory: page?.directory.path ?? prev.directory,
      openSingleRoot: false,
      exactName: filter.keyword === undefined && prev.exactName,
      page: 1,
      ...filter,
    }))
  }
  function directory(name: string) {
    change({ directory: name, keyword: '', kind: '' })
  }
  function jump(to: Destination) {
    if (busy) return
    setHistory(undefined)
    if (to.taskId === taskId && to.recordId === recordId) {
      change({
        ...locationQuery(to),
        kind: '',
        compareId: undefined,
        change: '',
        order: 'path',
      })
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
                <div ref={results} tabIndex={-1} role="region" aria-label={t('recovery.entries')}>
                  {writable && selected.size > 0 && (
                    <RecoverySelection
                      selected={selected}
                      files={summary.files}
                      size={summary.size}
                      disabled={!selectable || busy || loading}
                      preparing={restore.preparing}
                      onRemove={(row) => setSelected((prev) => toggleSelection(prev, [row], false))}
                      onClear={() => setSelected(new Map())}
                      onStart={() => void restore.open([...selected.keys()])}
                    />
                  )}
                  {error ? (
                    <div className="bx-recovery-empty">
                      <Alert
                        type="error"
                        content={point?.hasManifest === false ? t('recovery.noManifest') : error}
                      />
                      <div className="bx-actions">
                        <Button onClick={refresh}>{t('common.retry')}</Button>
                        {query.directory && (
                          <Button onClick={() => directory('')}>{t('recovery.returnRoot')}</Button>
                        )}
                        {!!point?.baseRecordId && (
                          <Button onClick={() => jump({ taskId, recordId: point.baseRecordId })}>
                            {t('recovery.base', { id: point.baseRecordId })}
                          </Button>
                        )}
                      </div>
                    </div>
                  ) : !page ? (
                    <div className="bx-recovery-empty">
                      <Spin tip={t('common.loading')} />
                    </div>
                  ) : page.entries.length ? (
                    <>
                      <CatalogTable
                        rows={page.entries}
                        compareId={page.compare?.id}
                        directory={query.directory}
                        selected={selected}
                        partial={summary.partial}
                        selectable={selectable}
                        disabled={busy || loading}
                        onSelect={(rows, checked) =>
                          setSelected((prev) => toggleSelection(prev, rows, checked))
                        }
                        onDirectory={directory}
                        onHistory={(path) => setHistory({ taskId, anchorId: recordId, path })}
                        onPrevious={(path) => jump({ taskId, recordId: page.compare?.id, path })}
                      />
                      <CatalogPagination
                        page={page}
                        onChange={(page, pageSize) => {
                          moveToResults.current = true
                          change({ page, pageSize })
                        }}
                      />
                    </>
                  ) : (
                    <div className="bx-recovery-empty">
                      <Empty
                        description={t(
                          query.keyword || query.kind
                            ? 'contents.empty'
                            : query.compareId
                              ? 'recovery.noChanges'
                              : 'recovery.emptyDirectory',
                        )}
                      />
                      {(query.keyword || query.kind) && (
                        <Button onClick={() => change({ keyword: '', kind: '' })}>
                          {t('common.reset')}
                        </Button>
                      )}
                      {query.keyword && (
                        <Button onClick={() => setHistory({ taskId, keyword: query.keyword })}>
                          {t('recovery.across')}
                        </Button>
                      )}
                    </div>
                  )}
                </div>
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
            setSelected(new Map())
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

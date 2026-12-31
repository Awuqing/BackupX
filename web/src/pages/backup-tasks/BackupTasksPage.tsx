import {
  Button,
  Checkbox,
  Alert,
  Dropdown,
  Menu,
  Empty,
  Input,
  Message,
  Select,
  Table,
  Tag,
  Typography,
  Upload,
} from '@arco-design/web-react'
import { lazy, useCallback, useEffect, useId, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import i18n from '../../i18n'
import { retentionLabel } from '../../components/backup-tasks/retention-label'
import { canScheduleVerification } from '../../utils/verification'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { FilterTabs } from '../../components/common/FilterTabs'
import { PageHeading } from '../../components/common/PageHeading'
import {
  IconSearch,
  IconMore,
  IconPlus,
  IconRefresh,
  IconDownload,
  IconUpload,
} from '../../components/icons'
import { backupEvents, useEventRefresh } from '../../hooks/useEventRefresh'
import {
  filterTaskScope,
  matchesTaskView,
  taskViews,
  protectionFilters,
  taskTags,
} from './task-filters'
import { TaskBatchDialog } from './TaskBatchDialog'
import { taskBatchRows, type BatchAction, type TaskBatch } from './task-batch'
import { TaskImportDrawer } from './TaskImportDrawer'
import { TaskRemovalDialog } from './TaskRemovalDialog'
import { BackupTaskDetailDrawer } from '../../components/backup-tasks/BackupTaskDetailDrawer'
import { TaskStorageLinks } from '../../components/backup-tasks/TaskStorageLinks'
import { BackupTaskFormDrawer } from '../../components/backup-tasks/BackupTaskFormDrawer'
import { DeferredContent } from '../../components/common/DeferredContent'
import {
  backupTaskTypeOptions,
  getBackupTaskStatusColor,
  getBackupTaskStatusLabel,
  getBackupTaskTypeLabel,
} from '../../components/backup-tasks/field-config'
import {
  batchRunTasks,
  batchToggleTasks,
  createBackupTask,
  exportBackupTasks,
  getBackupTask,
  listBackupTasks,
  runBackupTask,
  toggleBackupTask,
  updateBackupTask,
} from '../../services/backup-tasks'
import { listNodes } from '../../services/nodes'
import {
  createStorageTarget,
  listStorageTargets,
  testStorageTarget,
} from '../../services/storage-targets'
import type {
  BackupTaskDetail,
  BackupTaskPayload,
  BackupTaskSummary,
} from '../../types/backup-tasks'
import type { NodeSummary } from '../../types/nodes'
import type { StorageTargetPayload, StorageTargetSummary } from '../../types/storage-targets'
import { useAuthStore } from '../../stores/auth'
import { resolveErrorMessage } from '../../utils/error'
import { canWrite } from '../../utils/permissions'
import { TaskTags } from './TaskTags'
import { TaskTime } from './TaskTime'
import './task-list.css'

const pageSize = 10

const TaskDependencyGraph = lazy(() =>
  import('../../components/backup-tasks/TaskDependencyGraph').then((module) => ({
    default: module.TaskDependencyGraph,
  })),
)

export function BackupTasksPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const currentUser = useAuthStore((state) => state.user)
  const writable = canWrite(currentUser)
  const [tasks, setTasks] = useState<BackupTaskSummary[]>([])
  const [storageTargets, setStorageTargets] = useState<StorageTargetSummary[]>([])
  const [loading, setLoading] = useState(true)
  const [submitting, setSubmitting] = useState(false)
  const [drawerVisible, setDrawerVisible] = useState(false)
  const [detailVisible, setDetailVisible] = useState(false)
  const [editingTask, setEditingTask] = useState<BackupTaskDetail | null>(null)
  const [detailTask, setDetailTask] = useState<BackupTaskDetail | null>(null)
  const [error, setError] = useState('')
  const [localNodeId, setLocalNodeId] = useState<number | undefined>(undefined)
  const [nodes, setNodes] = useState<NodeSummary[]>([])
  const [filters, setFilters] = useSearchParams()
  const [showFilters, setShowFilters] = useState(false)
  const filterId = useId()
  const activeFilters = [
    filters.get('type'),
    filters.get('protection'),
    ...filters.getAll('tag'),
  ].filter(Boolean).length
  const [page, setPage] = useState(1)
  const [selection, setSelectedIds] = useState<number[]>([])
  const [showGraph, setShowGraph] = useState(false)
  const [batchResult, setBatchResult] = useState<TaskBatch>()
  const [batchLoading, setBatchLoading] = useState(false)
  const batchInFlight = useRef(false)
  const [removalIds, setRemovalIds] = useState<number[]>()
  const [importFile, setImportFile] = useState<File>()

  const enabledStorageTargets = useMemo(
    () => storageTargets.filter((item) => item.enabled),
    [storageTargets],
  )

  const availableTags = useMemo(() => Array.from(new Set(tasks.flatMap(taskTags))).sort(), [tasks])
  const view = taskViews.find((item) => item.value === filters.get('view'))?.value ?? ''
  const scopedTasks = useMemo(
    () => filterTaskScope(tasks, filters, localNodeId),
    [tasks, filters, localNodeId],
  )
  const filteredTasks = useMemo(
    () => scopedTasks.filter((task) => matchesTaskView(task, view)),
    [scopedTasks, view],
  )
  const current = Math.min(page, Math.max(1, Math.ceil(filteredTasks.length / pageSize)))
  const pageIds = useMemo(
    () => filteredTasks.slice((current - 1) * pageSize, current * pageSize).map((task) => task.id),
    [current, filteredTasks],
  )
  const selectedIds = selection.filter((id) => pageIds.includes(id))
  const hasFilters = !!filters.toString()
  const exportLabel = selectedIds.length
    ? t('taskList.exportSome')
    : hasFilters
      ? t('taskList.exportFilter')
      : t('taskList.exportAll')
  const graphLabel = t(showGraph ? 'backup.hideGraph' : 'backup.graphTitle')
  const exportIds = selectedIds.length
    ? selectedIds
    : hasFilters
      ? filteredTasks.map((task) => task.id)
      : undefined

  useEffect(() => {
    setPage(1)
    setSelectedIds([])
  }, [filters])

  // 刷新可能改变分页边界。已离开本页的任务不能在下次刷新时自动恢复勾选。
  useEffect(() => {
    setPage((previous) => Math.min(previous, current))
    setSelectedIds((ids) =>
      ids.every((id) => pageIds.includes(id)) ? ids : ids.filter((id) => pageIds.includes(id)),
    )
  }, [current, pageIds])

  function changeFilter(key: string, value?: string | string[]) {
    const next = new URLSearchParams(filters)
    next.delete(key)
    for (const item of Array.isArray(value) ? value : [value]) {
      if (item) next.append(key, item)
    }
    setFilters(next, { replace: true })
  }

  const currentLoad = useRef<AbortController>()
  const drawerRequest = useRef<AbortController>()
  const loadData = useCallback(async (tasksOnly = false) => {
    if (tasksOnly && currentLoad.current) return
    currentLoad.current?.abort()
    const controller = new AbortController()
    currentLoad.current = controller
    const { signal } = controller
    if (!tasksOnly) setLoading(true)
    try {
      const [taskList, targetList, nodeList] = await Promise.all([
        listBackupTasks(signal),
        tasksOnly ? undefined : listStorageTargets(signal),
        tasksOnly ? undefined : listNodes(signal),
      ])
      if (signal.aborted) return
      setTasks(taskList)
      setDetailTask((current) => {
        if (!current) return null
        const latest = taskList.find((task) => task.id === current.id)
        return latest ? { ...current, ...latest } : current
      })
      if (targetList && nodeList) {
        setStorageTargets(targetList)
        setNodes(nodeList)
        setLocalNodeId(nodeList.find((n) => n.isLocal)?.id)
      }
      setError('')
    } catch (loadError) {
      if (!signal.aborted) setError(resolveErrorMessage(loadError, i18n.t('taskList.listFailed')))
    } finally {
      if (currentLoad.current === controller) {
        currentLoad.current = undefined
        setLoading(false)
      }
    }
  }, [])

  useEffect(() => {
    void loadData()
    return () => {
      currentLoad.current?.abort()
      currentLoad.current = undefined
      drawerRequest.current?.abort()
    }
  }, [loadData])
  useEventRefresh(
    backupEvents,
    () => void loadData(!error),
    tasks.some((task) => task.lastStatus === 'running') ? 15_000 : 60_000,
  )

  // 详情和编辑共用一个请求。切换抽屉后，即使旧请求已经返回，也不能覆盖新草稿。
  async function openTask(id: number, mode: 'edit' | 'detail') {
    drawerRequest.current?.abort()
    const controller = new AbortController()
    drawerRequest.current = controller
    try {
      const detail = await getBackupTask(id, controller.signal)
      if (controller.signal.aborted) return
      if (mode === 'edit') {
        setEditingTask(detail)
        setDrawerVisible(true)
      } else {
        setDetailTask(detail)
        setDetailVisible(true)
      }
    } catch (loadError) {
      if (!controller.signal.aborted) {
        Message.error(resolveErrorMessage(loadError, t('taskList.detailFailed')))
      }
    } finally {
      if (drawerRequest.current === controller) drawerRequest.current = undefined
    }
  }

  async function handleSubmit(value: BackupTaskPayload, taskId?: number) {
    setSubmitting(true)
    try {
      if (taskId) {
        await updateBackupTask(taskId, value)
        Message.success(t('taskList.updated'))
      } else {
        await createBackupTask(value)
        Message.success(t('taskList.created'))
      }
      setDrawerVisible(false)
      setEditingTask(null)
      await loadData()
    } finally {
      setSubmitting(false)
    }
  }

  async function handleToggle(task: BackupTaskSummary) {
    try {
      await toggleBackupTask(task.id, { enabled: !task.enabled })
      Message.success(task.enabled ? t('taskList.stopped') : t('taskList.started'))
      await loadData()
    } catch (toggleError) {
      Message.error(resolveErrorMessage(toggleError, t('taskList.toggleFailed')))
    }
  }

  async function handleRun(task: BackupTaskSummary) {
    try {
      const record = await runBackupTask(task.id)
      Message.success(t('taskList.running'))
      navigate(`/backup/records?taskId=${task.id}&recordId=${record.id}`)
    } catch (runError) {
      Message.error(resolveErrorMessage(runError, t('taskList.runFailed')))
    }
  }

  async function handleExport() {
    // 导出接口将空 ID 列表视为“全部”，不能把空筛选结果传过去。
    if (filteredTasks.length === 0) return
    try {
      await exportBackupTasks(exportIds)
      Message.success(
        exportIds ? t('taskList.exported', { count: exportIds.length }) : t('taskList.exportedAll'),
      )
    } catch (e) {
      Message.error(resolveErrorMessage(e, t('taskList.exportFailed')))
    }
  }

  async function runBatch(action: BatchAction) {
    if (!writable || batchInFlight.current || !selectedIds.length) return
    batchInFlight.current = true
    setBatchLoading(true)
    let result: TaskBatch
    try {
      const results =
        action === 'run'
          ? await batchRunTasks(selectedIds)
          : await batchToggleTasks(selectedIds, action === 'enable')
      result = { action, rows: taskBatchRows(selectedIds, tasks, results) }
    } catch (e) {
      result = {
        action,
        rows: taskBatchRows(selectedIds, tasks, []),
        error: resolveErrorMessage(e, t('batchTasks.failed')),
      }
    }

    // 只从当前选择中移除已提交且无需重试的任务，保留期间修改的其他勾选。
    const finished = new Set(
      result.rows.filter((row) => row.state !== 'rejected').map((row) => row.id),
    )
    setSelectedIds((previous) => previous.filter((id) => !finished.has(id)))
    if (action === 'run' || result.rows.some((row) => row.state !== 'accepted'))
      setBatchResult(result)
    else Message.success(t('batchTasks.done', { count: result.rows.length }))
    batchInFlight.current = false
    setBatchLoading(false)
    await loadData()
  }

  async function handleCreateStorageTarget(value: StorageTargetPayload) {
    const result = await createStorageTarget(value)
    Message.success(t('storage.created'))
    return result
  }

  async function reloadStorageTargets() {
    const targetList = await listStorageTargets()
    setStorageTargets(targetList)
  }

  const columns = [
    {
      title: t('taskList.taskNode'),
      dataIndex: 'name',
      className: 'bx-row-main',
      render: (_: unknown, task: BackupTaskSummary) => (
        <div className="bx-stack">
          <button
            type="button"
            className="bx-link"
            onClick={() => void openTask(task.id, 'detail')}
          >
            {task.name}
          </button>
          <div className="bx-muted">
            {getBackupTaskTypeLabel(task.type, t)} ·{' '}
            {task.nodePoolTag
              ? t('backup.poolName', { pool: task.nodePoolTag })
              : task.nodeName || t('taskList.host')}
          </div>
          <TaskTags
            tags={taskTags(task)}
            selected={filters.getAll('tag')}
            onChange={(values) => changeFilter('tag', values)}
          />
        </div>
      ),
    },
    {
      title: <span title={t('taskList.intro')}>{t('taskList.nextLocal')}</span>,
      dataIndex: 'cronExpr',
      render: (_: unknown, task: BackupTaskSummary) => (
        <div className="bx-stack">
          <span className="bx-mobile-label">{t('taskList.nextLocal')}</span>
          {!task.enabled ? (
            t('taskList.paused')
          ) : task.nextBackupAt ? (
            <TaskTime task={task} kind="backup" />
          ) : task.cronExpr ? (
            t('backup.noSchedule')
          ) : task.dependsOnTaskIds?.length ? (
            t('backup.onSuccess')
          ) : (
            t('taskList.manual')
          )}
          {task.enabled && task.nextBackupOutsideWindow && (
            <Tag size="small" color="orange">
              {t('taskList.outside')}
            </Tag>
          )}
        </div>
      ),
    },
    {
      title: t('taskList.targets'),
      dataIndex: 'storageTargetNames',
      render: (_: unknown, task: BackupTaskSummary) => {
        return (
          <div className="bx-stack">
            <span className="bx-mobile-label">{t('taskList.targets')}</span>
            <TaskStorageLinks task={task} targets={storageTargets} />
            <span className="bx-muted">{retentionLabel(task, t)}</span>
          </div>
        )
      },
    },
    {
      title: t('taskList.policy'),
      dataIndex: 'slaHoursRpo',
      render: (_: unknown, task: BackupTaskSummary) => (
        <div className="bx-stack">
          <span className="bx-mobile-label">{t('taskList.policy')}</span>
          {task.slaHoursRpo > 0 && (
            <Tag size="small" color="arcoblue">
              RPO {task.slaHoursRpo}h
            </Tag>
          )}
          {!canScheduleVerification(task) ? (
            <span className="bx-muted" title={t('records.verifyUnsupported')}>
              {t('backup.isolatedCheck')}
            </span>
          ) : task.verifyEnabled && task.verifyCronExpr?.trim() ? (
            task.enabled && task.nextVerifyAt ? (
              <TaskTime task={task} kind="verify" />
            ) : (
              <span className="bx-muted">{t('backup.verify')}</span>
            )
          ) : (
            !task.slaHoursRpo && <span className="bx-muted">{t('backup.unset')}</span>
          )}
        </div>
      ),
    },
    {
      title: t('backup.lastRun'),
      dataIndex: 'lastStatus',
      render: (_: unknown, task: BackupTaskSummary) => (
        <div className="bx-stack">
          <span className="bx-mobile-label">{t('backup.lastRun')}</span>
          <Tag color={getBackupTaskStatusColor(task.lastStatus)} size="small">
            {getBackupTaskStatusLabel(task.lastStatus, t) || t('taskList.never')}
          </Tag>
          <TaskTime task={task} kind="last" />
        </div>
      ),
    },
    {
      title: t('common.actions'),
      dataIndex: 'actions',
      width: writable ? 192 : 82,
      className: 'bx-row-actions',
      render: (_: unknown, task: BackupTaskSummary) => (
        <div className="bx-actions">
          <Link className="bx-link" to={`/backup/records?taskId=${task.id}`}>
            {t('taskList.records')}
          </Link>
          {!writable && task.type === 'file' && (
            <Link className="bx-link" to={`/restore/files?taskId=${task.id}`}>
              {t('menu.fileRecovery')}
            </Link>
          )}
          {writable && (
            <>
              <Button
                size="small"
                type="text"
                disabled={task.lastStatus === 'running'}
                onClick={() => void handleRun(task)}
              >
                {t('backup.runNow')}
              </Button>
              <Dropdown
                trigger="click"
                position="br"
                droplist={
                  <Menu
                    onClickMenuItem={(key) => {
                      if (key === 'files') navigate(`/restore/files?taskId=${task.id}`)
                      if (key === 'edit') void openTask(task.id, 'edit')
                      if (key === 'toggle') void handleToggle(task)
                      if (key === 'delete') setRemovalIds([task.id])
                    }}
                  >
                    {task.type === 'file' && (
                      <Menu.Item key="files">{t('menu.fileRecovery')}</Menu.Item>
                    )}
                    <Menu.Item key="edit">{t('common.edit')}</Menu.Item>
                    <Menu.Item key="toggle">
                      {task.enabled ? t('taskList.disable') : t('backup.enable')}
                    </Menu.Item>
                    <Menu.Item key="delete">
                      <Typography.Text type="error">{t('common.delete')}</Typography.Text>
                    </Menu.Item>
                  </Menu>
                }
              >
                <Button
                  size="small"
                  aria-label={t('storage.more', { name: task.name })}
                  icon={<IconMore />}
                />
              </Dropdown>
            </>
          )}
        </div>
      ),
    },
  ]

  return (
    <div className="bx-page">
      <PageHeading title={t('backup.tasks')}>
        <Button
          aria-label={t('taskList.refresh')}
          icon={<IconRefresh />}
          loading={loading}
          onClick={() => void loadData()}
        />
        {tasks.some((task) => task.dependsOnTaskIds?.length) && (
          <Button
            aria-expanded={showGraph}
            aria-label={graphLabel}
            onClick={() => setShowGraph(!showGraph)}
          >
            <span className="bx-task-long">{graphLabel}</span>
            <span className="bx-task-short">
              {t(showGraph ? 'backup.graphCloseShort' : 'backup.graphShort')}
            </span>
          </Button>
        )}
        <Button
          aria-label={exportLabel}
          title={exportLabel}
          disabled={!filteredTasks.length || loading}
          onClick={() => void handleExport()}
        >
          <span className="bx-task-long">{exportLabel}</span>
          <span className="bx-task-short">
            <IconDownload />
          </span>
        </Button>
        {writable && (
          <Upload
            accept=".json"
            showUploadList={false}
            beforeUpload={(file) => {
              setImportFile(file)
              return false
            }}
          >
            <Button aria-label={t('transfer.open')} title={t('transfer.open')}>
              <span className="bx-task-long">{t('transfer.open')}</span>
              <span className="bx-task-short">
                <IconUpload />
              </span>
            </Button>
          </Upload>
        )}
        {writable && (
          <Button
            type="primary"
            icon={<IconPlus />}
            disabled={enabledStorageTargets.length === 0}
            onClick={() => {
              drawerRequest.current?.abort()
              setEditingTask(null)
              setDrawerVisible(true)
            }}
          >
            {t('taskList.create')}
          </Button>
        )}
      </PageHeading>

      {error && <Alert type="error" content={error} />}
      {!error && !loading && writable && enabledStorageTargets.length === 0 && (
        <Alert
          type="info"
          content={
            <>
              {t('taskList.needTarget')}{' '}
              <Link className="bx-link" to="/storage-targets">
                {t('backup.storageTarget')}
              </Link>
            </>
          }
        />
      )}
      {showGraph && (
        <DeferredContent>
          <TaskDependencyGraph tasks={tasks} onSelect={(id) => void openTask(id, 'detail')} />
        </DeferredContent>
      )}

      <section className="bx-panel">
        <FilterTabs
          wrap
          compactCounts
          label={t('taskList.status')}
          value={view}
          options={taskViews.map((item) => ({
            ...item,
            label: t(item.label),
            collapseIfAll: item.value === 'enabled',
            count: scopedTasks.filter((task) => matchesTaskView(task, item.value)).length,
          }))}
          onChange={(value) => changeFilter('view', value)}
        />
        <div className="bx-tools bx-task-filters">
          <div className="bx-search-field">
            <Input
              aria-label={t('taskList.search')}
              allowClear
              prefix={<IconSearch />}
              placeholder={t('taskList.keyword')}
              value={filters.get('q') ?? ''}
              onChange={(value) => changeFilter('q', value)}
            />
            <div className="bx-task-filter-toggle">
              <Button
                aria-expanded={showFilters}
                aria-controls={filterId}
                onClick={() => setShowFilters((value) => !value)}
              >
                {t('records.filters')}
                {activeFilters > 0 && ' (' + activeFilters + ')'}
              </Button>
            </div>
          </div>
          <div className="bx-tools bx-task-refinements" id={filterId} data-expanded={showFilters}>
            <Select
              aria-label={t('backup.taskType')}
              allowClear
              placeholder={t('taskList.allTypes')}
              style={{ width: 148 }}
              options={backupTaskTypeOptions(t)}
              value={filters.get('type') || undefined}
              onChange={(value) => changeFilter('type', value)}
            />
            <Select
              aria-label={t('taskList.protection')}
              allowClear
              placeholder={t('taskList.protection')}
              style={{ width: 165 }}
              options={protectionFilters.map((item) => ({ ...item, label: t(item.label) }))}
              value={filters.get('protection') || undefined}
              onChange={(value) => changeFilter('protection', value)}
            />
            {(availableTags.length > 0 || filters.has('tag')) && (
              <Select
                aria-label={t('taskList.tags')}
                mode="multiple"
                placeholder={t('taskList.matchTags')}
                style={{ width: 190 }}
                value={filters.getAll('tag')}
                options={availableTags.map((tag) => ({ label: tag, value: tag }))}
                onChange={(values) => changeFilter('tag', values)}
                allowClear
              />
            )}
          </div>
          {(
            [
              ['taskId', t('taskList.task')],
              ['nodeId', t('dashboard.node')],
              ['nodePool', t('dashboard.pool')],
              ['storageTargetId', t('taskList.storage')],
            ] as const
          ).map(
            ([key, label]) =>
              filters.has(key) && (
                <Tag key={key} closable onClose={() => changeFilter(key)}>
                  {label} {key === 'nodePool' ? filters.get(key) : '#' + filters.get(key)}
                </Tag>
              ),
          )}
          {hasFilters && (
            <Button type="text" onClick={() => setFilters({}, { replace: true })}>
              {t('common.reset')}
            </Button>
          )}
        </div>

        {writable && selectedIds.length > 0 && (
          <div className="bx-tools" style={{ backgroundColor: 'var(--color-fill-2)' }}>
            <span>{t('batchTasks.selected', { count: selectedIds.length })}</span>
            <Button
              size="small"
              type="primary"
              loading={batchLoading}
              onClick={() => void runBatch('run')}
            >
              {t('batchTasks.run')}
            </Button>
            <Button size="small" loading={batchLoading} onClick={() => void runBatch('enable')}>
              {t('batchTasks.enable')}
            </Button>
            <Button size="small" loading={batchLoading} onClick={() => void runBatch('disable')}>
              {t('batchTasks.disable')}
            </Button>
            <Button
              size="small"
              status="danger"
              loading={batchLoading}
              onClick={() => setRemovalIds(selectedIds)}
            >
              {t('batchTasks.delete')}
            </Button>
            <Button size="small" type="text" onClick={() => setSelectedIds([])}>
              {t('common.cancel')}
            </Button>
          </div>
        )}

        <Table
          className="bx-data-table"
          border={false}
          key={filters.toString()}
          rowKey="id"
          loading={loading}
          columns={columns}
          data={filteredTasks}
          pagination={{
            current,
            pageSize,
            hideOnSinglePage: true,
            size: 'small',
            onChange: setPage,
          }}
          noDataElement={
            <Empty description={hasFilters ? t('taskList.noResults') : t('taskList.empty')} />
          }
          rowSelection={
            writable
              ? {
                  type: 'checkbox',
                  checkAll: false,
                  columnTitle: (
                    <div className="bx-task-page-check">
                      <span className="bx-mobile-label">{t('taskList.selectPage')}</span>
                      <Checkbox
                        aria-label={t('taskList.selectPage')}
                        disabled={!pageIds.length}
                        checked={pageIds.length > 0 && selectedIds.length === pageIds.length}
                        indeterminate={
                          selectedIds.length > 0 && selectedIds.length < pageIds.length
                        }
                        onChange={(checked) => setSelectedIds(checked ? pageIds : [])}
                      />
                    </div>
                  ),
                  checkboxProps: (task: BackupTaskSummary) => ({
                    'aria-label': t('taskList.selectTask', { name: task.name }),
                  }),
                  selectedRowKeys: selectedIds,
                  onChange: (keys) => setSelectedIds(keys.map((k) => Number(k))),
                }
              : undefined
          }
        />
      </section>

      <BackupTaskFormDrawer
        visible={drawerVisible}
        loading={submitting}
        initialValue={editingTask}
        storageTargets={storageTargets}
        localNodeId={localNodeId}
        nodes={nodes}
        allTasks={tasks.map((t) => ({ id: t.id, name: t.name }))}
        onCancel={() => {
          drawerRequest.current?.abort()
          setDrawerVisible(false)
          setEditingTask(null)
        }}
        onSubmit={handleSubmit}
        onReload={setEditingTask}
        onCreateStorageTarget={handleCreateStorageTarget}
        onTestStorageTarget={testStorageTarget}
        onStorageTargetCreated={reloadStorageTargets}
      />

      {writable && batchResult && (
        <TaskBatchDialog result={batchResult} close={() => setBatchResult(undefined)} />
      )}
      {writable && removalIds && (
        <TaskRemovalDialog
          ids={removalIds}
          onClose={() => setRemovalIds(undefined)}
          onChanged={(removed) => {
            const deleted = new Set(removed)
            setSelectedIds((prev) => prev.filter((id) => !deleted.has(id)))
            void loadData()
          }}
        />
      )}

      <BackupTaskDetailDrawer
        visible={detailVisible}
        task={detailTask}
        tasks={tasks}
        targets={storageTargets}
        localNodeId={localNodeId}
        onCancel={() => {
          drawerRequest.current?.abort()
          setDetailVisible(false)
          setDetailTask(null)
        }}
      />

      {writable && importFile && (
        <TaskImportDrawer
          file={importFile}
          close={() => setImportFile(undefined)}
          changed={() => void loadData()}
        />
      )}
    </div>
  )
}

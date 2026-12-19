import {
  Button,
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
  startGoogleDriveAuth,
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
import { formatDateTime } from '../../utils/format'
import './task-list.css'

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
  const selectedIds = useMemo(() => {
    const visible = new Set(filteredTasks.map((task) => task.id))
    return selection.filter((id) => visible.has(id))
  }, [filteredTasks, selection])
  const hasFilters = !!filters.toString()
  const exportLabel = selectedIds.length
    ? '导出选中 JSON'
    : hasFilters
      ? '导出筛选 JSON'
      : '导出 JSON'
  const graphLabel = t(showGraph ? 'backup.hideGraph' : 'backup.graphTitle')
  const exportIds = selectedIds.length
    ? selectedIds
    : hasFilters
      ? filteredTasks.map((task) => task.id)
      : undefined

  useEffect(() => {
    setSelectedIds([])
  }, [filters])

  function changeFilter(key: string, value?: string | string[]) {
    const next = new URLSearchParams(filters)
    next.delete(key)
    for (const item of Array.isArray(value) ? value : [value]) {
      if (item) next.append(key, item)
    }
    setFilters(next, { replace: true })
  }

  const currentLoad = useRef<AbortController>()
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
      if (!signal.aborted) setError(resolveErrorMessage(loadError, '加载备份任务失败'))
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
    }
  }, [loadData])
  useEventRefresh(
    backupEvents,
    () => void loadData(!error),
    tasks.some((task) => task.lastStatus === 'running') ? 15_000 : 60_000,
  )

  async function openEdit(id: number) {
    setSubmitting(true)
    try {
      const detail = await getBackupTask(id)
      setEditingTask(detail)
      setDrawerVisible(true)
    } catch (loadError) {
      Message.error(resolveErrorMessage(loadError, '加载任务详情失败'))
    } finally {
      setSubmitting(false)
    }
  }

  async function openDetail(id: number) {
    setSubmitting(true)
    try {
      const detail = await getBackupTask(id)
      setDetailTask(detail)
      setDetailVisible(true)
    } catch (loadError) {
      Message.error(resolveErrorMessage(loadError, '加载任务详情失败'))
    } finally {
      setSubmitting(false)
    }
  }

  async function handleSubmit(value: BackupTaskPayload, taskId?: number) {
    setSubmitting(true)
    try {
      if (taskId) {
        await updateBackupTask(taskId, value)
        Message.success('备份任务已更新')
      } else {
        await createBackupTask(value)
        Message.success('备份任务已创建')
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
      Message.success(task.enabled ? '任务已停用' : '任务已启用')
      await loadData()
    } catch (toggleError) {
      Message.error(resolveErrorMessage(toggleError, '切换任务状态失败'))
    }
  }

  async function handleRun(task: BackupTaskSummary) {
    try {
      const record = await runBackupTask(task.id)
      Message.success('已触发备份任务，正在打开执行日志')
      navigate(`/backup/records?taskId=${task.id}&recordId=${record.id}`)
    } catch (runError) {
      Message.error(resolveErrorMessage(runError, '触发备份任务失败'))
    }
  }

  async function handleExport() {
    // 导出接口将空 ID 列表视为“全部”，不能把空筛选结果传过去。
    if (filteredTasks.length === 0) return
    try {
      await exportBackupTasks(exportIds)
      Message.success(exportIds ? `已导出 ${exportIds.length} 个任务` : '已导出全部任务')
    } catch (e) {
      Message.error(resolveErrorMessage(e, '导出失败'))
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
    Message.success('存储目标已创建')
    return result
  }

  async function handleTestStorageTarget(value: StorageTargetPayload) {
    const result = await testStorageTarget(value)
    Message.success(result.message)
    return result
  }

  async function handleGoogleDriveAuth(value: StorageTargetPayload, targetId?: number) {
    const result = await startGoogleDriveAuth(value, targetId)
    window.open(result.authUrl, '_blank')
  }

  async function reloadStorageTargets() {
    const targetList = await listStorageTargets()
    setStorageTargets(targetList)
  }

  const columns = [
    {
      title: '任务 / 节点',
      dataIndex: 'name',
      className: 'bx-row-main',
      render: (_: unknown, task: BackupTaskSummary) => (
        <div className="bx-stack">
          <button type="button" className="bx-link" onClick={() => void openDetail(task.id)}>
            {task.name}
          </button>
          <div className="bx-muted">
            {getBackupTaskTypeLabel(task.type, t)} ·{' '}
            {task.nodePoolTag ? '节点池 ' + task.nodePoolTag : task.nodeName || '本机'}
          </div>
          <div className="bx-actions">
            {!task.enabled && <Tag size="small">已停用</Tag>}
            {taskTags(task).map((tag) => (
              <Tag key={tag} size="small">
                {tag}
              </Tag>
            ))}
          </div>
        </div>
      ),
    },
    {
      title: '下次备份 / 调度',
      dataIndex: 'cronExpr',
      render: (_: unknown, task: BackupTaskSummary) => (
        <div className="bx-stack">
          <span className="bx-mobile-label">下次备份</span>
          {task.nextBackupAt ? (
            <time dateTime={task.nextBackupAt}>{formatDateTime(task.nextBackupAt)}</time>
          ) : !task.enabled ? (
            '已停用'
          ) : task.cronExpr ? (
            '暂无触发时间'
          ) : task.dependsOnTaskIds?.length ? (
            '依赖触发'
          ) : (
            '手动执行'
          )}
          {task.cronExpr && <code className="bx-muted">{task.cronExpr}</code>}
          {task.nextBackupOutsideWindow && (
            <Tag size="small" color="orange">
              维护窗口外
            </Tag>
          )}
        </div>
      ),
    },
    {
      title: '存储 / 保留',
      dataIndex: 'storageTargetNames',
      render: (_: unknown, task: BackupTaskSummary) => {
        return (
          <div className="bx-stack">
            <span className="bx-mobile-label">存储 / 保留</span>
            <TaskStorageLinks task={task} targets={storageTargets} />
            <span className="bx-muted">{retentionLabel(task, t)}</span>
          </div>
        )
      },
    },
    {
      title: '保护策略',
      dataIndex: 'slaHoursRpo',
      render: (_: unknown, task: BackupTaskSummary) => (
        <div className="bx-stack">
          <span className="bx-mobile-label">保护策略</span>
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
            <Tag size="small" color="green">
              定时验证
            </Tag>
          ) : (
            !task.slaHoursRpo && <span className="bx-muted">未配置</span>
          )}
          {task.nextVerifyAt && (
            <time className="bx-muted" dateTime={task.nextVerifyAt}>
              {formatDateTime(task.nextVerifyAt)}
            </time>
          )}
        </div>
      ),
    },
    {
      title: '最近执行',
      dataIndex: 'lastStatus',
      render: (_: unknown, task: BackupTaskSummary) => (
        <div className="bx-stack">
          <span className="bx-mobile-label">最近执行</span>
          <Tag color={getBackupTaskStatusColor(task.lastStatus)} size="small">
            {getBackupTaskStatusLabel(task.lastStatus, t) || '未执行'}
          </Tag>
          {task.lastRunAt && (
            <time className="bx-muted" dateTime={task.lastRunAt}>
              {formatDateTime(task.lastRunAt)}
            </time>
          )}
        </div>
      ),
    },
    {
      title: '操作',
      dataIndex: 'actions',
      width: writable ? 192 : 82,
      className: 'bx-row-actions',
      render: (_: unknown, task: BackupTaskSummary) => (
        <div className="bx-actions">
          <Link className="bx-link" to={`/backup/records?taskId=${task.id}`}>
            记录
          </Link>
          {writable && (
            <>
              <Button
                size="small"
                type="text"
                disabled={task.lastStatus === 'running'}
                onClick={() => void handleRun(task)}
              >
                立即执行
              </Button>
              <Dropdown
                trigger="click"
                position="br"
                droplist={
                  <Menu
                    onClickMenuItem={(key) => {
                      if (key === 'edit') void openEdit(task.id)
                      if (key === 'toggle') void handleToggle(task)
                      if (key === 'delete') setRemovalIds([task.id])
                    }}
                  >
                    <Menu.Item key="edit">编辑</Menu.Item>
                    <Menu.Item key="toggle">{task.enabled ? '停用' : '启用'}</Menu.Item>
                    <Menu.Item key="delete">
                      <Typography.Text type="error">删除</Typography.Text>
                    </Menu.Item>
                  </Menu>
                }
              >
                <Button size="small" aria-label={task.name + ' 更多操作'} icon={<IconMore />} />
              </Dropdown>
            </>
          )}
        </div>
      ),
    },
  ]

  return (
    <div className="bx-page">
      <PageHeading title="备份任务" description="按本地时间显示。维护窗口外的备份将跳过本轮。">
        <Button
          aria-label="刷新任务"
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
              setEditingTask(null)
              setDrawerVisible(true)
            }}
          >
            新建任务
          </Button>
        )}
      </PageHeading>

      {error && <Alert type="error" content={error} />}
      {!error && !loading && writable && enabledStorageTargets.length === 0 && (
        <Alert
          type="info"
          content={
            <>
              创建任务前，请先添加或启用一个{' '}
              <Link className="bx-link" to="/storage-targets">
                存储目标
              </Link>
              。
            </>
          }
        />
      )}
      {showGraph && (
        <DeferredContent>
          <TaskDependencyGraph tasks={tasks} onSelect={(id) => void openDetail(id)} />
        </DeferredContent>
      )}

      <section className="bx-panel">
        <FilterTabs
          label={t('taskList.status')}
          value={view}
          options={taskViews.map((item) => ({
            ...item,
            label: t(item.label),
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
              取消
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
          pagination={{ pageSize: 10, hideOnSinglePage: true, size: 'small' }}
          noDataElement={
            <Empty description={hasFilters ? t('taskList.noResults') : t('taskList.empty')} />
          }
          rowSelection={
            writable
              ? {
                  type: 'checkbox',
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
        storageTargets={enabledStorageTargets}
        localNodeId={localNodeId}
        nodes={nodes}
        allTasks={tasks.map((t) => ({ id: t.id, name: t.name }))}
        onCancel={() => {
          setDrawerVisible(false)
          setEditingTask(null)
        }}
        onSubmit={handleSubmit}
        onCreateStorageTarget={handleCreateStorageTarget}
        onTestStorageTarget={handleTestStorageTarget}
        onGoogleDriveAuth={handleGoogleDriveAuth}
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

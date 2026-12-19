import {
  Button,
  Alert,
  Dropdown,
  Menu,
  Empty,
  Input,
  Message,
  Modal,
  Select,
  Table,
  Tag,
  Typography,
  Upload,
} from '@arco-design/web-react'
import { lazy, useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { retentionLabel } from '../../components/backup-tasks/retention-label'
import { canScheduleVerification } from '../../utils/verification'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { FilterTabs } from '../../components/common/FilterTabs'
import { PageHeading } from '../../components/common/PageHeading'
import { IconSearch, IconMore, IconPlus, IconRefresh } from '../../components/icons'
import { backupEvents, useEventRefresh } from '../../hooks/useEventRefresh'
import {
  filterTaskScope,
  matchesTaskView,
  taskViews,
  protectionFilters,
  taskTags,
} from './task-filters'
import { BackupTaskDetailDrawer } from '../../components/backup-tasks/BackupTaskDetailDrawer'
import { BackupTaskFormDrawer } from '../../components/backup-tasks/BackupTaskFormDrawer'
import { DeferredContent } from '../../components/common/DeferredContent'
import {
  backupTaskTypeOptions,
  getBackupTaskStatusColor,
  getBackupTaskStatusLabel,
  getBackupTaskTypeLabel,
} from '../../components/backup-tasks/field-config'
import {
  batchDeleteTasks,
  batchRunTasks,
  batchToggleTasks,
  createBackupTask,
  deleteBackupTask,
  exportBackupTasks,
  getBackupTask,
  importBackupTasks,
  listBackupTasks,
  runBackupTask,
  toggleBackupTask,
  updateBackupTask,
  type TaskImportResult,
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
  const [selection, setSelectedIds] = useState<number[]>([])
  const [showGraph, setShowGraph] = useState(false)
  const [batchLoading, setBatchLoading] = useState(false)
  const [importResults, setImportResults] = useState<TaskImportResult[] | null>(null)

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

  async function handleDelete(task: BackupTaskSummary) {
    if (!window.confirm(`确定删除任务“${task.name}”吗？`)) {
      return
    }
    try {
      await deleteBackupTask(task.id)
      Message.success('备份任务已删除')
      await loadData()
    } catch (deleteError) {
      Message.error(resolveErrorMessage(deleteError, '删除备份任务失败'))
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

  // 上传 JSON 并导入任务
  async function handleImport(file: File): Promise<boolean> {
    try {
      const text = await file.text()
      const payload = JSON.parse(text)
      const results = await importBackupTasks(payload)
      setImportResults(results)
      const succ = results.filter((r) => r.success && !r.skipped).length
      const skipped = results.filter((r) => r.skipped).length
      Message.success(
        `导入完成：创建 ${succ} / 跳过 ${skipped} / 失败 ${results.length - succ - skipped}`,
      )
      await loadData()
    } catch (e) {
      Message.error(resolveErrorMessage(e, '导入失败'))
    }
    return false // 阻止 Arco Upload 自动上传
  }

  // 批量操作辅助
  async function runBatch(action: 'run' | 'enable' | 'disable' | 'delete') {
    if (selectedIds.length === 0) {
      Message.info('请先选择要操作的任务')
      return
    }
    if (
      action === 'delete' &&
      !window.confirm(`确定删除 ${selectedIds.length} 个任务？操作不可撤销。`)
    ) {
      return
    }
    setBatchLoading(true)
    try {
      let results
      switch (action) {
        case 'run':
          results = await batchRunTasks(selectedIds)
          break
        case 'enable':
          results = await batchToggleTasks(selectedIds, true)
          break
        case 'disable':
          results = await batchToggleTasks(selectedIds, false)
          break
        case 'delete':
          results = await batchDeleteTasks(selectedIds)
          break
      }
      const succ = results.filter((r) => r.success).length
      const fail = results.length - succ
      if (fail === 0) {
        Message.success(`成功处理 ${succ} 个任务`)
      } else {
        Message.warning(`成功 ${succ} / 失败 ${fail}，详情见通知`)
      }
      setSelectedIds([])
      await loadData()
    } catch (e) {
      Message.error(resolveErrorMessage(e, '批量操作失败'))
    } finally {
      setBatchLoading(false)
    }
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
            {getBackupTaskTypeLabel(task.type)} ·{' '}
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
            {task.storageTargetNames?.join('、') || task.storageTargetName || '—'}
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
            {getBackupTaskStatusLabel(task.lastStatus) || '未执行'}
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
                      if (key === 'delete') void handleDelete(task)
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
          <Button aria-expanded={showGraph} onClick={() => setShowGraph(!showGraph)}>
            {t(showGraph ? 'backup.hideGraph' : 'backup.graphTitle')}
          </Button>
        )}
        <Button disabled={!filteredTasks.length || loading} onClick={() => void handleExport()}>
          {selectedIds.length ? '导出选中 JSON' : hasFilters ? '导出筛选 JSON' : '导出 JSON'}
        </Button>
        {writable && (
          <Upload accept=".json" showUploadList={false} beforeUpload={(file) => handleImport(file)}>
            <Button>导入 JSON</Button>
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
          label="任务状态"
          value={view}
          options={taskViews.map((item) => ({
            ...item,
            count: scopedTasks.filter((task) => matchesTaskView(task, item.value)).length,
          }))}
          onChange={(value) => changeFilter('view', value)}
        />
        <div className="bx-tools">
          <div className="bx-search-field">
            <Input
              aria-label="搜索任务"
              allowClear
              prefix={<IconSearch />}
              placeholder="任务、节点、存储或标签"
              value={filters.get('q') ?? ''}
              onChange={(value) => changeFilter('q', value)}
            />
          </div>
          <Select
            aria-label="备份类型"
            allowClear
            placeholder="全部类型"
            style={{ width: 148 }}
            options={[...backupTaskTypeOptions]}
            value={filters.get('type') || undefined}
            onChange={(value) => changeFilter('type', value)}
          />
          <Select
            aria-label="保护配置"
            allowClear
            placeholder="保护配置"
            style={{ width: 165 }}
            options={protectionFilters}
            value={filters.get('protection') || undefined}
            onChange={(value) => changeFilter('protection', value)}
          />
          {availableTags.length > 0 && (
            <Select
              aria-label="任务标签"
              mode="multiple"
              placeholder="同时包含标签"
              style={{ width: 190 }}
              value={filters.getAll('tag')}
              options={availableTags.map((tag) => ({ label: tag, value: tag }))}
              onChange={(values) => changeFilter('tag', values)}
              allowClear
            />
          )}
          {(
            [
              ['taskId', '任务'],
              ['nodeId', '节点'],
              ['nodePool', '节点池'],
              ['storageTargetId', '存储'],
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
              重置筛选
            </Button>
          )}
        </div>

        {writable && selectedIds.length > 0 && (
          <div className="bx-tools" style={{ backgroundColor: 'var(--color-fill-2)' }}>
            <Typography.Text bold>已选 {selectedIds.length} 个任务：</Typography.Text>
            <Button
              size="small"
              type="primary"
              loading={batchLoading}
              onClick={() => void runBatch('run')}
            >
              批量执行
            </Button>
            <Button size="small" loading={batchLoading} onClick={() => void runBatch('enable')}>
              批量启用
            </Button>
            <Button size="small" loading={batchLoading} onClick={() => void runBatch('disable')}>
              批量停用
            </Button>
            <Button
              size="small"
              status="danger"
              loading={batchLoading}
              onClick={() => void runBatch('delete')}
            >
              批量删除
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
          noDataElement={<Empty description={hasFilters ? '当前筛选下无任务' : '暂无备份任务'} />}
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

      <Modal
        visible={importResults !== null}
        title="导入结果"
        footer={null}
        onCancel={() => setImportResults(null)}
        style={{ width: 640 }}
      >
        {importResults && (
          <Table
            rowKey="name"
            pagination={false}
            data={importResults}
            size="small"
            columns={[
              { title: '任务名', dataIndex: 'name' },
              {
                title: '状态',
                render: (_: unknown, r: TaskImportResult) =>
                  r.skipped ? (
                    <Tag color="gray" bordered>
                      跳过
                    </Tag>
                  ) : r.success ? (
                    <Tag color="green" bordered>
                      创建
                    </Tag>
                  ) : (
                    <Tag color="red" bordered>
                      失败
                    </Tag>
                  ),
              },
              { title: 'ID', dataIndex: 'taskId', render: (v?: number) => (v ? `#${v}` : '-') },
              { title: '说明', dataIndex: 'error', render: (v?: string) => v || '-' },
            ]}
          />
        )}
      </Modal>
    </div>
  )
}

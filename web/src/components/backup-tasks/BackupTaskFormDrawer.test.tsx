import '../../i18n'
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import * as taskService from '../../services/backup-tasks'
import type { BackupTaskDetail, BackupTaskPayload } from '../../types/backup-tasks'
import type { StorageTargetDetail } from '../../types/storage-targets'
import { BackupTaskFormDrawer } from './BackupTaskFormDrawer'

vi.mock('../storage-targets/StorageTargetFormDrawer', () => ({
  StorageTargetFormDrawer: ({
    visible,
    onSubmit,
  }: {
    visible: boolean
    onSubmit: () => Promise<void>
  }) => (visible ? <button onClick={onSubmit}>完成快速创建</button> : null),
}))
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})
function target(id: number): StorageTargetDetail {
  return {
    id,
    name: 'archive ' + id,
    enabled: true,
    description: '',
    type: 'local_disk',
    config: {},
    starred: false,
    lastTestStatus: 'unknown',
    updatedAt: '',
  }
}
function setup() {
  return {
    visible: true,
    initialValue: null,
    loading: false,
    storageTargets: [target(1)],
    onSubmit: vi.fn(async () => {}),
    onCancel: vi.fn(),
  }
}
async function fill() {
  fireEvent.change(await screen.findByPlaceholderText(/生产站点每日备份/), {
    target: { value: 'Site A' },
  })
  fireEvent.click(screen.getByRole('button', { name: '下一步' }))
  fireEvent.change(await screen.findByPlaceholderText(/源路径 1/), {
    target: { value: '/example/site' },
  })
  fireEvent.click(screen.getByRole('button', { name: '下一步' }))
}
it('uses the template editor without creating or scheduling a task', async () => {
  const props = setup()
  const onDescriptionChange = vi.fn()
  render(<BackupTaskFormDrawer {...props} template={{ description: '', onDescriptionChange }} />)
  expect(await screen.findByText('新建任务模板')).toBeInTheDocument()
  fireEvent.change(screen.getByLabelText('模板名称'), { target: { value: '站点预设' } })
  fireEvent.change(screen.getByLabelText('模板说明（可选）'), { target: { value: '用于备用机' } })
  expect(onDescriptionChange).toHaveBeenCalledWith('用于备用机', expect.anything())
  fireEvent.click(screen.getByLabelText('创建后启用任务'))
  fireEvent.click(screen.getByRole('button', { name: '下一步' }))
  fireEvent.change(await screen.findByPlaceholderText(/源路径 1/), { target: { value: '/srv' } })
  fireEvent.click(screen.getByRole('button', { name: '下一步' }))
  fireEvent.click(screen.getByRole('button', { name: '保存模板' }))
  expect(props.onSubmit).toHaveBeenCalledWith(
    expect.objectContaining({ name: '站点预设', enabled: false, sourcePaths: ['/srv'] }),
    undefined,
  )
})

it('preserves the current step and draft when a second storage target is created', async () => {
  const props = {
    ...setup(),
    onCreateStorageTarget: vi.fn(async () => target(2)),
    onStorageTargetCreated: vi.fn(async () => {}),
  }
  const { rerender } = render(<BackupTaskFormDrawer {...props} />)
  await fill()
  fireEvent.click(screen.getByRole('button', { name: /快速新建/ }))
  fireEvent.click(screen.getByRole('button', { name: '完成快速创建' }))
  await waitFor(() => expect(props.onStorageTargetCreated).toHaveBeenCalledOnce())
  rerender(<BackupTaskFormDrawer {...props} storageTargets={[target(1), target(2)]} />)
  fireEvent.click(screen.getByRole('button', { name: '保存任务' }))
  expect(props.onSubmit).toHaveBeenCalledWith(
    expect.objectContaining({
      name: 'Site A',
      sourcePaths: ['/example/site'],
      storageTargetIds: [1, 2],
    }),
    undefined,
  )
})

it('defaults to an enabled favorite and refuses an all-disabled target list', async () => {
  const props = setup()
  const disabled = { ...target(1), enabled: false, starred: true }
  const favorite = { ...target(3), starred: true }
  const first = render(
    <BackupTaskFormDrawer {...props} storageTargets={[disabled, target(2), favorite]} />,
  )
  await fill()
  fireEvent.click(screen.getByRole('button', { name: '保存任务' }))
  expect(props.onSubmit).toHaveBeenCalledWith(
    expect.objectContaining({ storageTargetId: 3, storageTargetIds: [3] }),
    undefined,
  )
  first.unmount()
  render(<BackupTaskFormDrawer {...props} storageTargets={[disabled]} />)
  await fill()
  fireEvent.click(screen.getByRole('button', { name: '保存任务' }))
  expect(screen.getByText('请选择至少一个存储目标')).toBeInTheDocument()
  expect(props.onSubmit).toHaveBeenCalledOnce()
})

it('uses the new database default port and keeps a scoped MySQL name across PITR toggles', async () => {
  const props = setup()
  render(<BackupTaskFormDrawer {...props} />)
  fireEvent.change(await screen.findByPlaceholderText(/生产站点每日备份/), {
    target: { value: 'DB' },
  })
  fireEvent.click(screen.getByText('文件目录'))
  fireEvent.click(await screen.findByText('PostgreSQL'))
  fireEvent.click(screen.getByRole('button', { name: '下一步' }))
  expect(screen.getByDisplayValue('5432')).toBeInTheDocument()
  fireEvent.change(screen.getByLabelText('数据库密码'), { target: { value: 'postgres-only' } })
  fireEvent.change(screen.getByPlaceholderText('例如：127.0.0.1'), {
    target: { value: 'db.invalid' },
  })
  expect(screen.getByLabelText('数据库密码')).toHaveValue('')
  fireEvent.change(screen.getByLabelText('数据库密码'), { target: { value: 'new-password' } })
  fireEvent.click(screen.getByRole('button', { name: '上一步' }))
  fireEvent.click(screen.getByText('PostgreSQL'))
  fireEvent.click(await screen.findByText('MySQL'))
  fireEvent.click(screen.getByRole('button', { name: '下一步' }))
  expect(screen.getByDisplayValue('3306')).toBeInTheDocument()
  expect(screen.getByLabelText('数据库密码')).toHaveValue('')
  fireEvent.change(screen.getByPlaceholderText(/数据库名称（多个/), { target: { value: 'orders' } })
  const toggle = screen.getByLabelText('启用 MySQL 指定时间点恢复')
  fireEvent.click(toggle)
  expect(screen.getByDisplayValue('*（整个实例）')).toHaveAttribute('readonly')
  fireEvent.click(toggle)
  expect(screen.getByDisplayValue('orders')).toBeInTheDocument()
})

it.each(['MongoDB', 'SAP HANA'])(
  'keeps %s on one database and validates long names before saving',
  async (kind) => {
    const props = setup()
    render(<BackupTaskFormDrawer {...props} />)
    fireEvent.change(await screen.findByLabelText('任务名称'), {
      target: { value: 'Scoped database' },
    })
    fireEvent.click(screen.getByText('文件目录'))
    fireEvent.click(await screen.findByText(kind))
    const next = () => fireEvent.click(screen.getByRole('button', { name: '下一步' }))
    next()
    const enter = (label: string, value: string) =>
      fireEvent.change(screen.getByLabelText(label), { target: { value } })
    enter('数据库主机', 'db.invalid')
    enter('数据库用户', 'operator')
    enter('数据库名称', 'one,two')
    enter('数据库密码', 'fixture')
    if (kind === 'MongoDB') {
      expect(screen.getByText(/Database Tools 100.3.0/)).toBeInTheDocument()
    } else {
      expect(screen.getByText(/实例编号仅用于日志/)).toBeInTheDocument()
      fireEvent.click(screen.getByLabelText('通过 SYSTEMDB 连接'))
      expect(screen.getByLabelText('数据库密码')).toHaveValue('')
      expect(screen.getByText(/请使用系统库端口/)).toBeInTheDocument()
      enter('数据库密码', 'system-fixture')
    }
    next()
    expect(screen.getByText(/每项任务仅支持一个库名/)).toBeVisible()
    expect(screen.getByLabelText('数据库名称')).toHaveValue('one,two')
    enter('数据库名称', '名'.repeat(256))
    next()
    expect(screen.getByText(/总长度不能超过 255/)).toBeInTheDocument()
    enter('数据库名称', 'orders')
    next()
    expect(screen.getByLabelText('存储目标')).toBeInTheDocument()
    expect(props.onSubmit).not.toHaveBeenCalled()
  },
)

it('keeps a pool on the selected agents and prevents local-only backup modes', async () => {
  const props = setup()
  render(<BackupTaskFormDrawer {...props} localNodeId={1} />)
  fireEvent.change(await screen.findByPlaceholderText(/按标签从在线源服务器/), {
    target: { value: 'west' },
  })
  await fill()
  fireEvent.click(screen.getByRole('button', { name: '上一步' }))
  expect(screen.queryByRole('button', { name: /浏览/ })).toBeNull()
  expect(screen.getByText(/任务运行时才会选定服务器/)).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: '下一步' }))
  fireEvent.click(screen.getByText('全量备份'))
  const option = await screen.findByText('差异备份（仅文件、本机）')
  fireEvent.click(option)
  fireEvent.click(screen.getByRole('button', { name: '保存任务' }))
  expect(props.onSubmit).toHaveBeenCalledWith(
    expect.objectContaining({ nodeId: 0, nodePoolTag: 'west', backupMode: 'full' }),
    undefined,
  )
})

it('keeps invalid entries on their step and preserves edits when the server rejects a save', async () => {
  const props = setup()
  props.onSubmit.mockRejectedValueOnce(new Error('计划表达式无效'))
  render(<BackupTaskFormDrawer {...props} />)
  fireEvent.click(await screen.findByRole('button', { name: '下一步' }))
  expect(screen.getByRole('alert')).toHaveTextContent('请输入任务名称')
  fireEvent.change(screen.getByPlaceholderText(/生产站点每日备份/), { target: { value: 'Files' } })
  fireEvent.click(screen.getByRole('button', { name: '下一步' }))
  fireEvent.click(screen.getByRole('button', { name: '下一步' }))
  expect(screen.getByRole('alert')).toHaveTextContent('请输入至少一个源路径')
  fireEvent.change(screen.getByPlaceholderText(/源路径 1/), { target: { value: '/srv/project' } })
  fireEvent.click(screen.getByRole('button', { name: '下一步' }))
  expect(props.onSubmit).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', { name: '保存任务' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('计划表达式无效')
  fireEvent.click(screen.getByRole('button', { name: '上一步' }))
  expect(screen.queryByRole('alert')).toBeNull()
  expect(screen.getByDisplayValue('/srv/project')).toBeInTheDocument()
})

it('saves an independent deep file verification schedule', async () => {
  const props = setup()
  render(<BackupTaskFormDrawer {...props} />)
  await fill()
  fireEvent.click(screen.getByLabelText('启用定时验证'))
  fireEvent.click(screen.getByRole('button', { name: '每天 02:00' }))
  fireEvent.click(screen.getByText('深度验证'))
  expect(screen.getByText(/请预留下载和解压/)).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: '保存任务' }))
  expect(props.onSubmit).toHaveBeenCalledWith(
    expect.objectContaining({
      verifyEnabled: true,
      verifyMode: 'deep',
      verifyCronExpr: expect.stringContaining('2'),
    }),
    undefined,
  )
})

function savedTask(): BackupTaskDetail {
  return {
    id: 27,
    dbPath: '',
    sourcePath: '',
    sourcePaths: [],
    excludePatterns: [],
    tags: '',
    nodeId: 0,
    storageTargetName: 'archive 1',
    storageTargetIds: [1],
    storageTargetNames: ['archive 1'],
    backupMode: 'full',
    diffFullIntervalDays: 7,
    encrypt: false,
    keepDaily: 0,
    keepWeekly: 0,
    keepMonthly: 0,
    keepYearly: 0,
    lastStatus: 'idle',
    verifyMode: 'quick',
    verifyEnabled: false,
    verifyCronExpr: '',
    replicationTargetIds: [],
    dependsOnTaskIds: [],
    slaHoursRpo: 0,
    alertOnConsecutiveFails: 1,
    maintenanceWindows: '',
    createdAt: '2026-01-02T03:04:05Z',
    updatedAt: '2026-02-02T03:04:05.987654321+08:00',
    type: 'saphana',
    name: 'Daily',
    dbName: 'FIN',
    dbHost: 'db.invalid',
    dbPort: 30015,
    dbUser: 'ops',
    maskedFields: ['dbPassword'],
    extraConfig: { backupChannels: 3, instanceNumber: '03' },
    storageTargetId: 1,
    cronExpr: '',
    retentionDays: 3,
    maxBackups: 0,
    compression: 'none',
    enabled: false,
  }
}

it('requires an explicit correction before saving an old multi-prefix HANA task', async () => {
  const props = setup()
  const value = savedTask()
  const { rerender } = render(<BackupTaskFormDrawer {...props} initialValue={value} />)
  const next = () => fireEvent.click(screen.getByRole('button', { name: '下一步' }))
  await screen.findByDisplayValue('Daily')
  next()
  const fix = screen.getByRole('button', { name: '改为单通道' })
  next()
  expect(screen.queryByLabelText('存储目标')).toBeNull()
  fireEvent.click(fix)
  next()
  expect(screen.getByLabelText('存储目标')).toBeInTheDocument()
  expect(value.extraConfig?.backupChannels).toBe(3)
  expect(props.onSubmit).not.toHaveBeenCalled()
  rerender(
    <BackupTaskFormDrawer
      {...props}
      initialValue={{ ...value, updatedAt: '2026-02-03T05:00:00Z' }}
    />,
  )
  fireEvent.click(screen.getByRole('button', { name: '保存任务' }))
  expect(props.onSubmit).toHaveBeenCalledWith(
    expect.objectContaining({ expectedUpdatedAt: value.updatedAt }),
    value.id,
  )
})

it('keeps a stale draft until the user explicitly loads the reviewed task version', async () => {
  const task: BackupTaskDetail = {
    ...savedTask(),
    type: 'file',
    sourcePath: '/srv',
    sourcePaths: ['/srv'],
    extraConfig: undefined,
  }
  const latest = {
    ...task,
    updatedAt: '2026-02-03T05:00:00Z',
    cronExpr: '15 2 * * *',
    dbHost: 'private-field.invalid',
  }
  const fetchTask = vi
    .spyOn(taskService, 'getBackupTask')
    .mockRejectedValueOnce(new Error('read failed'))
    .mockResolvedValue(latest)
  const props = { ...setup(), onReload: vi.fn() }
  props.onSubmit.mockRejectedValueOnce({
    isAxiosError: true,
    response: { status: 409, data: { code: 'BACKUP_TASK_CHANGED' } },
  })
  const { rerender } = render(<BackupTaskFormDrawer {...props} initialValue={task} />)
  const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
  fireEvent.change(await screen.findByDisplayValue('Daily'), { target: { value: 'My changes' } })
  click('下一步')
  click('下一步')
  click('保存任务')
  expect(await screen.findByText('未能读取最新版本，草稿已保留。')).toBeVisible()
  expect(screen.queryByText('放弃草稿并加载')).toBeNull()
  click('重试')
  expect(await screen.findByText('15 2 * * *')).toBeVisible()
  expect(screen.getByText('My changes')).toBeVisible()
  expect(document.body.textContent).not.toContain('private-field.invalid')
  click('保留草稿')
  expect(props.onReload).not.toHaveBeenCalled()
  expect(screen.queryByRole('button', { name: '保存任务' })).toBeNull()
  click('上一步')
  click('上一步')
  expect(screen.getByLabelText('任务名称')).toHaveValue('My changes')
  click('下一步')
  click('下一步')
  click('核对最新版本')
  fireEvent.click(await screen.findByRole('button', { name: '放弃草稿并加载' }))
  expect(fetchTask).toHaveBeenCalledWith(task.id, expect.any(AbortSignal))
  expect(props.onReload).toHaveBeenCalledWith(latest)
  expect(props.onSubmit).toHaveBeenCalledOnce()
  vi.spyOn(taskService, 'previewSchedule').mockResolvedValue([])
  rerender(<BackupTaskFormDrawer {...props} initialValue={latest} />)
  expect(await screen.findByDisplayValue('Daily')).toBeVisible()
  click('下一步')
  click('下一步')
  click('保存任务')
  expect(props.onSubmit).toHaveBeenLastCalledWith(
    expect.objectContaining({ expectedUpdatedAt: latest.updatedAt, cronExpr: latest.cronExpr }),
    latest.id,
  )
})

it('keeps chosen maintenance hours when reviewing the source before saving', async () => {
  const props = setup()
  render(<BackupTaskFormDrawer {...props} />)
  fireEvent.change(await screen.findByLabelText('任务名称'), { target: { value: 'Site A' } })
  const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
  fireEvent.click(screen.getByText('维护窗口'))
  click('选择时段')
  click('周末')
  click('应用时段')
  click('下一步')
  fireEvent.change(await screen.findByPlaceholderText(/源路径 1/), {
    target: { value: '/srv/site' },
  })
  click('上一步')
  const raw = 'days=sat|sun,time=22:00-06:00'
  expect(screen.getByLabelText('允许执行的时段')).toHaveValue(raw)
  expect(screen.getByLabelText('允许执行的时段')).toBeVisible()
  click('下一步')
  click('下一步')
  click('保存任务')
  expect(props.onSubmit).toHaveBeenCalledWith(
    expect.objectContaining({ maintenanceWindows: raw }),
    undefined,
  )
})

it('names an unavailable destination and waits for an explicit correction', async () => {
  const props = setup()
  const { rerender } = render(<BackupTaskFormDrawer {...props} />)
  await fill()
  rerender(
    <BackupTaskFormDrawer
      {...props}
      storageTargets={[{ ...target(1), enabled: false }, target(2)]}
    />,
  )
  expect(screen.getByText(/停用或不存在.*archive 1/)).toBeVisible()
  fireEvent.click(screen.getByRole('button', { name: '保存任务' }))
  expect(props.onSubmit).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', { name: '移除不可用目标' }))
  expect(screen.queryByText(/停用或不存在.*archive 1/)).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: '保存任务' }))
  expect(screen.getByText('请选择至少一个存储目标')).toBeVisible()
  expect(props.onSubmit).not.toHaveBeenCalled()
})

it('requires an explicit choice before changing replica targets to CDC repositories', async () => {
  const props = { ...setup(), storageTargets: [target(1), target(2)], onSubmit: vi.fn() }
  const first = render(<BackupTaskFormDrawer {...props} />)
  await fill()
  const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
  click('保存任务')
  const initialValue = { ...props.onSubmit.mock.calls[0][0], replicationTargetIds: [2] }
  first.unmount()
  props.onSubmit.mockClear()
  render(<BackupTaskFormDrawer {...props} initialValue={initialValue} />)
  await screen.findByDisplayValue('Site A')
  click('下一步')
  click('下一步')
  fireEvent.click(screen.getByText('全量备份'))
  fireEvent.click(await screen.findByText('CDC 去重仓库（仅文件、本机）'))
  expect(screen.getByText(/处理原副本目标「archive 2」/)).toBeVisible()
  click('保存任务')
  expect(props.onSubmit).not.toHaveBeenCalled()
  click('改为直接写入')
  click('保存任务')
  expect(props.onSubmit).toHaveBeenCalledWith(
    expect.objectContaining({
      storageTargetId: 1,
      storageTargetIds: [1, 2],
      replicationTargetIds: [],
      backupMode: 'repository',
    }),
    undefined,
  )
  expect(initialValue.replicationTargetIds).toEqual([2])
})

it('does not apply a late storage refresh to a new task draft', async () => {
  let finish!: () => void
  const props = {
    ...setup(),
    onCreateStorageTarget: vi.fn(async () => target(2)),
    onStorageTargetCreated: vi.fn(
      () =>
        new Promise<void>((resolve) => {
          finish = resolve
        }),
    ),
  }
  const { rerender } = render(<BackupTaskFormDrawer {...props} />)
  await fill()
  fireEvent.click(screen.getByRole('button', { name: /快速新建/ }))
  fireEvent.click(screen.getByRole('button', { name: '完成快速创建' }))
  await waitFor(() => expect(props.onStorageTargetCreated).toHaveBeenCalledOnce())
  rerender(<BackupTaskFormDrawer {...props} visible={false} />)
  rerender(<BackupTaskFormDrawer {...props} storageTargets={[target(1), target(2)]} />)
  await fill()
  await act(async () => finish())
  fireEvent.click(screen.getByRole('button', { name: '保存任务' }))
  expect(props.onSubmit).toHaveBeenCalledWith(
    expect.objectContaining({ storageTargetIds: [1] }),
    undefined,
  )
})

it('warns about shared archive roots while editing source paths', async () => {
  render(<BackupTaskFormDrawer {...setup()} />)
  fireEvent.change(await screen.findByPlaceholderText(/生产站点每日备份/), {
    target: { value: 'Site' },
  })
  fireEvent.click(screen.getByRole('button', { name: '下一步' }))
  fireEvent.change(await screen.findByPlaceholderText(/源路径 1/), {
    target: { value: '/srv/site/' },
  })
  fireEvent.click(screen.getByRole('button', { name: /添加源路径/ }))
  const second = screen.getByPlaceholderText(/源路径 2/)
  fireEvent.change(second, { target: { value: '/opt/site' } })
  expect(screen.getByText(/归档中都叫「site」/)).toBeVisible()
  fireEvent.change(second, { target: { value: '/opt/static' } })
  expect(screen.queryByText(/归档中都叫/)).toBeNull()
})

it('clears MySQL PITR and SQL Server extraConfig when switching task type to SAP HANA', async () => {
  const onSubmit = vi.fn<(value: BackupTaskPayload, taskId?: number) => Promise<void>>(
    async () => {},
  )
  const props = { ...setup(), onSubmit }
  const { unmount } = render(<BackupTaskFormDrawer {...props} />)
  fireEvent.change(await screen.findByLabelText('任务名称'), { target: { value: 'Migration DB' } })
  fireEvent.click(screen.getByText('文件目录'))
  fireEvent.click(await screen.findByText('MySQL'))
  fireEvent.click(screen.getByRole('button', { name: '下一步' }))
  fireEvent.change(screen.getByLabelText('数据库主机'), { target: { value: 'db.invalid' } })
  fireEvent.change(screen.getByLabelText('数据库用户'), { target: { value: 'ops' } })
  fireEvent.change(screen.getByLabelText('数据库密码'), { target: { value: 'secret-mysql' } })
  fireEvent.click(screen.getByLabelText('启用 MySQL 指定时间点恢复'))
  fireEvent.click(screen.getByRole('button', { name: '上一步' }))
  fireEvent.click(screen.getByText('MySQL'))
  fireEvent.click(await screen.findByText('SAP HANA'))
  fireEvent.click(screen.getByRole('button', { name: '下一步' }))
  fireEvent.change(screen.getByLabelText('数据库名称'), { target: { value: 'FIN' } })
  fireEvent.change(screen.getByLabelText('数据库密码'), { target: { value: 'secret-hana' } })
  fireEvent.click(screen.getByRole('button', { name: '下一步' }))
  fireEvent.click(screen.getByRole('button', { name: '保存任务' }))
  expect(onSubmit).toHaveBeenCalledOnce()
  const fromMysql = onSubmit.mock.calls[0][0]
  expect(fromMysql.type).toBe('saphana')
  expect(fromMysql.extraConfig).toEqual({
    backupType: 'data',
    backupLevel: 'full',
    backupChannels: 1,
    maxRetries: 3,
    instanceNumber: '',
  })
  expect(fromMysql.extraConfig).not.toHaveProperty('mysqlPitr')
  expect(fromMysql.extraConfig).not.toHaveProperty('fullIntervalHours')

  unmount()
  onSubmit.mockClear()
  render(<BackupTaskFormDrawer {...props} />)
  fireEvent.change(await screen.findByLabelText('任务名称'), { target: { value: 'SQL to HANA' } })
  fireEvent.click(screen.getByText('文件目录'))
  fireEvent.click(await screen.findByText('SQL Server (VDI)'))
  fireEvent.click(screen.getByRole('button', { name: '下一步' }))
  fireEvent.change(screen.getByLabelText('Windows 实例名称（可选）'), {
    target: { value: 'SQLEXPRESS' },
  })
  fireEvent.click(screen.getByLabelText('信任服务器证书'))
  fireEvent.click(screen.getByRole('button', { name: '上一步' }))
  fireEvent.click(screen.getByText('SQL Server (VDI)'))
  fireEvent.click(await screen.findByText('SAP HANA'))
  fireEvent.click(screen.getByRole('button', { name: '下一步' }))
  fireEvent.change(screen.getByLabelText('数据库用户'), { target: { value: 'ops' } })
  fireEvent.change(screen.getByLabelText('数据库名称'), { target: { value: 'FIN' } })
  fireEvent.change(screen.getByLabelText('数据库密码'), { target: { value: 'secret-hana' } })
  fireEvent.click(screen.getByRole('button', { name: '下一步' }))
  fireEvent.click(screen.getByRole('button', { name: '保存任务' }))
  expect(onSubmit).toHaveBeenCalledOnce()
  const fromSql = onSubmit.mock.calls[0][0]
  expect(fromSql.type).toBe('saphana')
  expect(fromSql.extraConfig).not.toHaveProperty('instanceName')
  expect(fromSql.extraConfig).not.toHaveProperty('trustServerCertificate')
})

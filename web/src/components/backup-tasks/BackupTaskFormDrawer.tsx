import {
  Alert,
  Button,
  Divider,
  Drawer,
  Input,
  InputNumber,
  Select,
  Space,
  Steps,
  Switch,
  Typography,
  Grid,
} from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { VerificationModePicker } from '../verification-records/VerificationModePicker'
import { supportsDeepMode, supportsVerification } from '../../utils/verification'
import { IconDelete, IconPlus } from '../icons'
import { useEffect, useMemo, useRef, useState } from 'react'
import { resolveErrorMessage } from '../../utils/error'
import { CronInput } from '../CronInput'
import '../common/edit-drawer.css'
import './task-editor.css'
import { SchedulePreview } from './SchedulePreview'
import type {
  StorageTargetDetail,
  StorageTargetPayload,
  StorageTargetSummary,
} from '../../types/storage-targets'
import type { StorageConnectionTestResult } from '../../types/storage-targets'
import type {
  BackupMode,
  BackupTaskDetail,
  BackupTaskPayload,
  BackupTaskType,
} from '../../types/backup-tasks'
import type { NodeSummary } from '../../types/nodes'
import { DatabasePicker } from '../common/DatabasePicker'
import { DirectoryPicker } from '../common/DirectoryPicker'
import { StorageTargetFormDrawer } from '../storage-targets/StorageTargetFormDrawer'
import { StorageTargetName } from '../storage-targets/StorageTargetName'
import { SourceServerSelector } from './SourceServerSelector'
import {
  backupCompressionOptions,
  backupTaskTypeOptions,
  defaultSapHanaExtraConfig,
  getDefaultPort,
  isDatabaseBackupTask,
  isFileBackupTask,
  isSapHanaBackupTask,
  isSQLiteBackupTask,
  sapHanaBackupLevelOptions,
  sapHanaBackupTypeOptions,
  type SapHanaExtraConfig,
} from './field-config'

interface BackupTaskFormDrawerProps {
  visible: boolean
  loading: boolean
  initialValue:
    BackupTaskDetail | (BackupTaskPayload & { id?: undefined; maskedFields?: string[] }) | null
  template?: { description: string; onDescriptionChange: (value: string) => void }
  storageTargets: StorageTargetSummary[]
  localNodeId?: number
  nodes?: NodeSummary[]
  /** 系统内全部任务，用于上游依赖多选 */
  allTasks?: { id: number; name: string }[]
  onCancel: () => void
  onSubmit: (value: BackupTaskPayload, taskId?: number) => Promise<void>
  onCreateStorageTarget?: (value: StorageTargetPayload) => Promise<StorageTargetDetail>
  onTestStorageTarget?: (
    value: StorageTargetPayload,
    targetId?: number,
  ) => Promise<StorageConnectionTestResult>
  onGoogleDriveAuth?: (value: StorageTargetPayload, targetId?: number) => Promise<void>
  onStorageTargetCreated?: () => Promise<void>
}

function createEmptyDraft(storageTargets?: StorageTargetSummary[]): BackupTaskPayload {
  const preferred =
    storageTargets?.find((target) => target.enabled && target.starred) ??
    storageTargets?.find((target) => target.enabled)
  const defaultIds = preferred ? [preferred.id] : []
  return {
    name: '',
    type: 'file',
    enabled: true,
    cronExpr: '',
    sourcePath: '',
    sourcePaths: [''],
    excludePatterns: [],
    dbHost: '',
    dbPort: 0,
    dbUser: '',
    dbPassword: '',
    dbName: '',
    dbPath: '',
    storageTargetId: defaultIds[0] ?? 0,
    storageTargetIds: defaultIds,
    nodeId: 0,
    nodePoolTag: '',
    tags: '',
    retentionDays: 30,
    compression: 'gzip',
    encrypt: false,
    maxBackups: 10,
    keepDaily: 0,
    keepWeekly: 0,
    keepMonthly: 0,
    keepYearly: 0,
    backupMode: 'full',
    diffFullIntervalDays: 7,
    extraConfig: undefined,
    verifyEnabled: false,
    verifyCronExpr: '',
    verifyMode: 'quick',
    slaHoursRpo: 0,
    alertOnConsecutiveFails: 1,
    replicationTargetIds: [],
    maintenanceWindows: '',
    dependsOnTaskIds: [],
  }
}

export function BackupTaskFormDrawer({
  visible,
  loading,
  initialValue,
  template,
  storageTargets,
  localNodeId,
  nodes,
  allTasks,
  onCancel,
  onSubmit,
  onCreateStorageTarget,
  onTestStorageTarget,
  onGoogleDriveAuth,
  onStorageTargetCreated,
}: BackupTaskFormDrawerProps) {
  const [draft, setDraft] = useState<BackupTaskPayload>(createEmptyDraft())
  const [excludePatternsText, setExcludePatternsText] = useState('')
  const [currentStep, setCurrentStep] = useState(0)
  const [error, setError] = useState('')
  const [quickCreateVisible, setQuickCreateVisible] = useState(false)
  const [quickCreateLoading, setQuickCreateLoading] = useState(false)
  const [quickCreateTesting, setQuickCreateTesting] = useState(false)
  const draftId = useRef<number>()
  const stepHeader = useRef<HTMLDivElement>(null)
  const { t } = useTranslation()
  const nameLabel = template ? t('template.name') : '任务名称'
  const hasPool = Boolean(draft.nodePoolTag?.trim())
  const usesAgent = (draft.nodeId > 0 && draft.nodeId !== localNodeId) || hasPool
  const browseNodeId = hasPool ? undefined : draft.nodeId || localNodeId
  const mysqlPitrEnabled = draft.type === 'mysql' && draft.extraConfig?.mysqlPitr === true
  const canVerify = supportsVerification(draft.type, mysqlPitrEnabled)
  const keepsPassword =
    initialValue?.type === draft.type && initialValue.maskedFields?.includes('dbPassword')

  useEffect(() => {
    if (!visible) {
      draftId.current = undefined
      setQuickCreateVisible(false)
      return
    }
    // 快速新建存储会刷新选项，只有打开抽屉或切换任务时才初始化草稿。
    const id = initialValue?.id ?? 0
    if (draftId.current === id) return
    draftId.current = id

    if (!initialValue) {
      const nextDraft = createEmptyDraft(storageTargets)
      setDraft(nextDraft)
      setExcludePatternsText('')
      setCurrentStep(0)
      setError('')
      return
    }

    const editTargetIds =
      initialValue.storageTargetIds?.length > 0
        ? initialValue.storageTargetIds
        : initialValue.storageTargetId > 0
          ? [initialValue.storageTargetId]
          : []
    // 编辑时：sourcePaths 优先，为空回退 sourcePath
    const editSourcePaths =
      initialValue.sourcePaths?.length > 0
        ? initialValue.sourcePaths
        : initialValue.sourcePath
          ? [initialValue.sourcePath]
          : ['']
    setDraft({
      name: initialValue.name,
      type: initialValue.type,
      enabled: initialValue.enabled,
      cronExpr: initialValue.cronExpr,
      sourcePath: initialValue.sourcePath,
      sourcePaths: editSourcePaths,
      excludePatterns: initialValue.excludePatterns ?? [],
      dbHost: initialValue.dbHost,
      dbPort: initialValue.dbPort,
      dbUser: initialValue.dbUser,
      dbPassword: '',
      dbName: initialValue.dbName,
      dbPath: initialValue.dbPath,
      storageTargetId: editTargetIds[0] ?? 0,
      storageTargetIds: editTargetIds,
      nodeId: initialValue.nodeId ?? 0,
      nodePoolTag: initialValue.nodePoolTag ?? '',
      tags: initialValue.tags ?? '',
      retentionDays: initialValue.retentionDays,
      compression: initialValue.compression,
      encrypt: initialValue.encrypt,
      maxBackups: initialValue.maxBackups,
      keepDaily: initialValue.keepDaily ?? 0,
      keepWeekly: initialValue.keepWeekly ?? 0,
      keepMonthly: initialValue.keepMonthly ?? 0,
      keepYearly: initialValue.keepYearly ?? 0,
      backupMode: initialValue.backupMode ?? 'full',
      diffFullIntervalDays: initialValue.diffFullIntervalDays ?? 7,
      extraConfig: initialValue.extraConfig,
      verifyEnabled: initialValue.verifyEnabled ?? false,
      verifyCronExpr: initialValue.verifyCronExpr ?? '',
      verifyMode: (initialValue.verifyMode ?? 'quick') as 'quick' | 'deep',
      slaHoursRpo: initialValue.slaHoursRpo ?? 0,
      alertOnConsecutiveFails: initialValue.alertOnConsecutiveFails ?? 1,
      replicationTargetIds: initialValue.replicationTargetIds ?? [],
      maintenanceWindows: initialValue.maintenanceWindows ?? '',
      dependsOnTaskIds: initialValue.dependsOnTaskIds ?? [],
    })
    setExcludePatternsText((initialValue.excludePatterns ?? []).join('\n'))
    setCurrentStep(0)
    setError('')
  }, [initialValue, storageTargets, visible])

  useEffect(() => {
    if (!visible) return
    const content = stepHeader.current?.closest('.arco-drawer-content')
    if (content) content.scrollTop = 0
  }, [currentStep, visible])

  const storageTargetOptions = useMemo(() => {
    const sorted = [...storageTargets].sort((a, b) => {
      if (a.starred !== b.starred) return a.starred ? -1 : 1
      return 0
    })
    return sorted.map((item) => ({
      label: <StorageTargetName name={item.name} starred={item.starred} />,
      value: item.id,
      disabled: !item.enabled,
    }))
  }, [storageTargets])

  function updateDraft(patch: Partial<BackupTaskPayload>) {
    setDraft((current) => ({ ...current, ...patch }))
  }

  function updateTaskType(value: BackupTaskType) {
    if (draft.type === value) return
    setDraft((current) => ({
      ...current,
      type: value,
      sourcePath: value === 'file' ? current.sourcePath : '',
      sourcePaths: value === 'file' ? current.sourcePaths : [''],
      excludePatterns: value === 'file' ? current.excludePatterns : [],
      dbHost:
        value === 'sqlserver' ? 'localhost' : isDatabaseBackupTask(value) ? current.dbHost : '',
      dbPort: getDefaultPort(value),
      backupMode: 'full',
      nodePoolTag: value === 'sqlserver' ? '' : current.nodePoolTag,
      verifyEnabled: supportsVerification(value) && current.verifyEnabled,
      verifyMode: supportsDeepMode(value) ? current.verifyMode : 'quick',
      dbUser: isDatabaseBackupTask(value) ? current.dbUser : '',
      dbPassword: '',
      dbName: '',
      dbPath: value === 'sqlite' ? current.dbPath : '',
      // 切换到 SAP HANA 时初始化扩展配置；切换到其他类型时清空
      extraConfig:
        value === 'saphana'
          ? ({
              ...defaultSapHanaExtraConfig(),
              ...(current.extraConfig as SapHanaExtraConfig | undefined),
            } as unknown as Record<string, unknown>)
          : undefined,
    }))
    if (value !== 'file') {
      setExcludePatternsText('')
    }
  }

  // 更新 SAP HANA 扩展配置的辅助函数
  function updateHanaExtraConfig(patch: Partial<SapHanaExtraConfig>) {
    setDraft((current) => {
      const merged: SapHanaExtraConfig = {
        ...defaultSapHanaExtraConfig(),
        ...(current.extraConfig as SapHanaExtraConfig | undefined),
        ...patch,
      }
      return { ...current, extraConfig: merged as unknown as Record<string, unknown> }
    })
  }

  function validateStep(step: number, value: BackupTaskPayload) {
    if (step === 0) {
      if (!value.name.trim()) return template ? t('template.nameRequired') : '请输入任务名称'
      if (hasPool && (value.type === 'sqlserver' || mysqlPitrEnabled))
        return '请为当前备份方式选择固定源服务器'
      return ''
    }
    if (step === 2) {
      if (!value.storageTargetIds || value.storageTargetIds.length === 0) {
        return '请选择至少一个存储目标'
      }
      if (value.verifyEnabled && !canVerify) return t('records.verifyUnsupported')
      if (value.verifyEnabled && !value.verifyCronExpr.trim()) return '请填写验证 Cron 表达式'
      if (value.retentionDays < 0) {
        return '保留天数不能小于 0'
      }
      if (value.maxBackups < 0) {
        return '最大保留份数不能小于 0'
      }
      if (value.backupMode !== 'full' && usesAgent) {
        return '差异备份和 CDC 仓库模式仅支持 Master 本机执行'
      }
      if (value.backupMode === 'repository' && value.replicationTargetIds.length > 0) {
        return 'CDC 仓库模式请直接多选存储目标，不能使用对象级副本复制'
      }
      return ''
    }
    if (isFileBackupTask(value.type)) {
      const validPaths = (value.sourcePaths ?? []).filter((p) => p.trim())
      if (validPaths.length === 0 && !value.sourcePath.trim()) {
        return '请输入至少一个源路径'
      }
    }
    if (isSQLiteBackupTask(value.type) && !value.dbPath.trim()) {
      return '请输入 SQLite 数据库路径'
    }
    if (isDatabaseBackupTask(value.type)) {
      if (!value.dbHost.trim()) {
        return '请输入数据库主机'
      }
      if (!Number.isInteger(value.dbPort) || value.dbPort <= 0 || value.dbPort > 65535) {
        return '请输入正确的数据库端口'
      }
      if (!value.dbUser.trim()) {
        return '请输入数据库用户名'
      }
      if (!keepsPassword && (!value.dbPassword.trim() || value.dbPassword.trim() === '********')) {
        return '请输入数据库密码'
      }
      if (!mysqlPitrEnabled && !value.dbName.trim()) {
        return '请输入数据库名称'
      }
    }
    if (value.type === 'sqlserver') {
      if (value.dbName.includes(',') || /[\r\n]/.test(value.dbName))
        return 'SQL Server 每个任务只能填写一个数据库'
    }
    return ''
  }

  function changeStep(next: number) {
    const validationError = next > currentStep ? validateStep(currentStep, draft) : ''
    setError(validationError)
    if (!validationError) setCurrentStep(next)
  }

  async function handleSubmit() {
    const validSourcePaths = (draft.sourcePaths ?? []).filter((p) => p.trim())
    const nextValue: BackupTaskPayload = {
      ...draft,
      dbName: mysqlPitrEnabled ? '*' : draft.dbName,
      verifyMode: supportsDeepMode(draft.type) ? draft.verifyMode : 'quick',
      sourcePaths: validSourcePaths,
      sourcePath: validSourcePaths[0] ?? draft.sourcePath,
      excludePatterns: excludePatternsText
        .split('\n')
        .map((item) => item.trim())
        .filter(Boolean),
    }
    for (const step of [0, 1, 2]) {
      const validationError = validateStep(step, nextValue)
      if (validationError) {
        setCurrentStep(step)
        setError(validationError)
        return
      }
    }
    setError('')
    try {
      await onSubmit(nextValue, initialValue?.id)
    } catch (cause) {
      setError(resolveErrorMessage(cause, template ? t('template.saveFailed') : '保存备份任务失败'))
    }
  }

  function renderBasicStep() {
    return (
      <Space direction="vertical" size={18} className="bx-task-fields">
        <div className="bx-task-pair">
          <div>
            <Typography.Text>{nameLabel}</Typography.Text>
            <Input
              aria-label={nameLabel}
              maxLength={template ? 128 : 100}
              value={draft.name}
              placeholder={template ? t('template.nameHint') : '例如：生产站点每日备份'}
              onChange={(value) => updateDraft({ name: value })}
            />
          </div>
          <div>
            <Typography.Text>备份类型</Typography.Text>
            <Select
              aria-label="备份类型"
              value={draft.type}
              options={backupTaskTypeOptions as unknown as { label: string; value: string }[]}
              onChange={(value) => updateTaskType(value as BackupTaskType)}
            />
          </div>
        </div>
        {template && (
          <div>
            <Typography.Text>{t('template.description')}</Typography.Text>
            <Input.TextArea
              aria-label={t('template.description')}
              value={template.description}
              onChange={template.onDescriptionChange}
              placeholder={t('template.descriptionHint')}
              autoSize={{ minRows: 2, maxRows: 4 }}
              maxLength={500}
              showWordLimit
            />
          </div>
        )}
        <SourceServerSelector
          nodeId={draft.nodeId ?? 0}
          nodePoolTag={draft.nodePoolTag ?? ''}
          localNodeId={localNodeId}
          nodes={nodes}
          fixedOnly={draft.type === 'sqlserver' || mysqlPitrEnabled}
          onNodeChange={(nodeId) => {
            // 固定源服务器与服务器池互斥；CDC 仓库仍固定在 Master 单写者。
            updateDraft(
              nodeId > 0
                ? {
                    nodeId,
                    nodePoolTag: '',
                    backupMode: nodeId !== localNodeId ? 'full' : draft.backupMode,
                  }
                : { nodeId },
            )
          }}
          onNodePoolTagChange={(value) =>
            updateDraft({
              nodePoolTag: value,
              nodeId: value.trim() ? 0 : draft.nodeId,
              backupMode: value.trim() ? 'full' : draft.backupMode,
            })
          }
        />
        <div>
          <Typography.Text>执行计划</Typography.Text>
          <CronInput
            value={draft.cronExpr}
            onChange={(value) => updateDraft({ cronExpr: value })}
          />
          {visible && <SchedulePreview expr={draft.cronExpr} windows={draft.maintenanceWindows} />}
        </div>
        <Space align="center" size="medium">
          <Typography.Text>{template ? t('template.enableOnApply') : '启用任务'}</Typography.Text>
          <Switch
            aria-label={template ? t('template.enableOnApply') : '启用任务'}
            checked={draft.enabled}
            onChange={(checked) => updateDraft({ enabled: checked })}
          />
        </Space>
      </Space>
    )
  }

  function updateSourcePath(index: number, value: string) {
    setDraft((current) => {
      const next = [...(current.sourcePaths ?? [''])]
      next[index] = value
      return { ...current, sourcePaths: next, sourcePath: next[0] ?? '' }
    })
  }

  function addSourcePath() {
    setDraft((current) => ({
      ...current,
      sourcePaths: [...(current.sourcePaths ?? ['']), ''],
    }))
  }

  function removeSourcePath(index: number) {
    setDraft((current) => {
      const next = [...(current.sourcePaths ?? [''])]
      next.splice(index, 1)
      if (next.length === 0) next.push('')
      return { ...current, sourcePaths: next, sourcePath: next[0] ?? '' }
    })
  }

  function renderSourceStep() {
    const paths = draft.sourcePaths?.length > 0 ? draft.sourcePaths : ['']
    return (
      <Space direction="vertical" size={18} className="bx-task-fields">
        {hasPool && (
          <Alert
            type="info"
            content="任务运行时才会选定服务器。请手动填写源配置，并确认池内各节点均可访问。"
          />
        )}
        {isFileBackupTask(draft.type) ? (
          <>
            <div>
              <Typography.Text>源路径</Typography.Text>
              <Space direction="vertical" size="medium" style={{ width: '100%' }}>
                {paths.map((p, index) => (
                  <Grid.Row key={index} gutter={8} align="center">
                    <Grid.Col flex="1" style={{ minWidth: 0 }}>
                      <DirectoryPicker
                        value={p}
                        placeholder={`源路径 ${index + 1}，例如：/var/www/html`}
                        mode="directory"
                        nodeId={browseNodeId}
                        onChange={(value) => updateSourcePath(index, value)}
                      />
                    </Grid.Col>
                    <Grid.Col flex="none">
                      <Button
                        type="text"
                        aria-label={`移除源路径 ${index + 1}`}
                        icon={<IconDelete />}
                        status="danger"
                        disabled={paths.length <= 1}
                        onClick={() => removeSourcePath(index)}
                      />
                    </Grid.Col>
                  </Grid.Row>
                ))}
                <Button type="dashed" long icon={<IconPlus />} onClick={addSourcePath}>
                  添加源路径
                </Button>
              </Space>
            </div>
            <div>
              <Typography.Text>排除规则</Typography.Text>
              <Input.TextArea
                value={excludePatternsText}
                placeholder={'每行一条，例如\nnode_modules\n*.log'}
                autoSize={{ minRows: 4, maxRows: 8 }}
                onChange={(value) => setExcludePatternsText(value)}
              />
            </div>
          </>
        ) : null}

        {isSQLiteBackupTask(draft.type) ? (
          <div>
            <Typography.Text>SQLite 数据库文件</Typography.Text>
            <DirectoryPicker
              value={draft.dbPath}
              placeholder="例如：/data/app.db"
              mode="file"
              nodeId={browseNodeId}
              onChange={(value) => updateDraft({ dbPath: value })}
            />
          </div>
        ) : null}

        {isDatabaseBackupTask(draft.type) ? (
          <>
            <div>
              <Typography.Text>数据库主机</Typography.Text>
              <Input
                value={draft.dbHost}
                placeholder="例如：127.0.0.1"
                onChange={(value) => updateDraft({ dbHost: value })}
              />
            </div>
            <div>
              <Typography.Text>数据库端口</Typography.Text>
              <InputNumber
                style={{ width: '100%' }}
                aria-label="数据库端口"
                value={draft.dbPort}
                min={1}
                max={65535}
                precision={0}
                onChange={(value) => updateDraft({ dbPort: Number(value ?? 0) })}
              />
            </div>
            <div>
              <Typography.Text>数据库用户名</Typography.Text>
              <Input
                value={draft.dbUser}
                placeholder="例如：backup"
                onChange={(value) => updateDraft({ dbUser: value })}
              />
            </div>
            <div>
              <Typography.Text>数据库密码</Typography.Text>
              <Input.Password
                aria-label="数据库密码"
                autoComplete="new-password"
                value={draft.dbPassword}
                placeholder={keepsPassword ? '留空表示保持原密码' : '请输入数据库密码'}
                onChange={(value) => updateDraft({ dbPassword: value })}
              />
            </div>
            {draft.type === 'mysql' && (
              <div>
                <Typography.Text>MySQL 日志增量 / 指定时间点恢复（PITR）</Typography.Text>
                <Switch
                  aria-label="启用 MySQL 指定时间点恢复"
                  disabled={Boolean(draft.nodePoolTag?.trim()) && !mysqlPitrEnabled}
                  checked={mysqlPitrEnabled}
                  onChange={(mysqlPitr) =>
                    updateDraft({
                      verifyEnabled: mysqlPitr ? false : draft.verifyEnabled,
                      extraConfig: { fullIntervalHours: 24, ...draft.extraConfig, mysqlPitr },
                    })
                  }
                />
                {draft.nodePoolTag?.trim() && (
                  <Typography.Paragraph type="secondary">
                    指定时间点恢复需要固定节点，请返回上一步清空服务器池标签。
                  </Typography.Paragraph>
                )}
                {mysqlPitrEnabled && (
                  <Space direction="vertical" style={{ width: '100%', marginTop: 8 }}>
                    <Typography.Text type="secondary">
                      备份整个 MySQL 实例（数据库名称为 *）。周期性创建全量基线，其间归档基线以来的
                      binlog；恢复自动应用基线与日志。 需要 MySQL 8.0+ 客户端工具、开启 binlog
                      和复制读取权限；仅保证 InnoDB，备份期间避免 DDL。归档间隔由任务计划决定。
                    </Typography.Text>
                    <InputNumber
                      prefix="全量间隔（小时）"
                      min={1}
                      max={720}
                      precision={0}
                      value={Number(draft.extraConfig?.fullIntervalHours ?? 24)}
                      onChange={(fullIntervalHours) =>
                        updateDraft({
                          extraConfig: { ...draft.extraConfig, fullIntervalHours },
                        })
                      }
                    />
                  </Space>
                )}
              </div>
            )}
            <div>
              <Typography.Text>数据库名称</Typography.Text>
              {mysqlPitrEnabled ? (
                <Input value="*（整个实例）" readOnly />
              ) : !hasPool && (draft.type === 'mysql' || draft.type === 'postgresql') ? (
                <DatabasePicker
                  dbType={draft.type}
                  dbHost={draft.dbHost}
                  dbPort={draft.dbPort}
                  dbUser={draft.dbUser}
                  dbPassword={draft.dbPassword}
                  nodeId={draft.nodeId}
                  value={draft.dbName}
                  onChange={(value) => updateDraft({ dbName: value })}
                />
              ) : (
                <Input
                  value={draft.dbName}
                  placeholder="例如：app_prod"
                  onChange={(value) => updateDraft({ dbName: value })}
                />
              )}
            </div>
            {draft.type === 'sqlserver' ? (
              <>
                <Alert
                  type="info"
                  content="VDI 组件须安装在 SQL Server 所在主机。请选择该固定节点，主机填 localhost 或回环 IP，账号需要 sysadmin。每个任务备份一个数据库，使用 COPY_ONLY 完整备份；暂不支持自动验证演练，请在隔离环境恢复验证。"
                />
                <div>
                  <Typography.Text>Windows 实例名称（可选）</Typography.Text>
                  <Input
                    value={String(draft.extraConfig?.instanceName ?? '')}
                    placeholder="默认实例留空，例如 SQLEXPRESS；端口填写该实例实际 TCP 端口"
                    onChange={(instanceName) =>
                      updateDraft({ extraConfig: { ...draft.extraConfig, instanceName } })
                    }
                  />
                </div>
                <Space>
                  <Typography.Text>信任服务器证书（仅用于自签名证书）</Typography.Text>
                  <Switch
                    checked={draft.extraConfig?.trustServerCertificate === true}
                    onChange={(trustServerCertificate) =>
                      updateDraft({ extraConfig: { ...draft.extraConfig, trustServerCertificate } })
                    }
                  />
                </Space>
              </>
            ) : null}
            {isSapHanaBackupTask(draft.type) ? renderSapHanaExtraFields() : null}
          </>
        ) : null}
      </Space>
    )
  }

  function renderSapHanaExtraFields() {
    const hana: SapHanaExtraConfig = {
      ...defaultSapHanaExtraConfig(),
      ...(draft.extraConfig as SapHanaExtraConfig | undefined),
    }
    return (
      <>
        <Divider style={{ margin: '8px 0' }} orientation="left">
          <Typography.Text type="secondary">SAP HANA 扩展配置</Typography.Text>
        </Divider>
        <div>
          <Typography.Text>备份类型</Typography.Text>
          <Select
            style={{ width: '100%' }}
            value={hana.backupType}
            options={[...sapHanaBackupTypeOptions]}
            onChange={(value) =>
              updateHanaExtraConfig({ backupType: value as SapHanaExtraConfig['backupType'] })
            }
          />
        </div>
        <div>
          <Typography.Text>备份级别</Typography.Text>
          <Select
            style={{ width: '100%' }}
            value={hana.backupLevel}
            options={[...sapHanaBackupLevelOptions]}
            disabled={hana.backupType === 'log'}
            onChange={(value) =>
              updateHanaExtraConfig({ backupLevel: value as SapHanaExtraConfig['backupLevel'] })
            }
          />
          {hana.backupType === 'log' ? (
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              日志备份不支持级别配置
            </Typography.Text>
          ) : null}
        </div>
        <div>
          <Typography.Text>并行通道数</Typography.Text>
          <InputNumber
            style={{ width: '100%' }}
            value={hana.backupChannels}
            min={1}
            max={32}
            onChange={(value) => updateHanaExtraConfig({ backupChannels: Number(value ?? 1) })}
          />
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            {'>'} 1 时启用 HANA 多路径并行备份
          </Typography.Text>
        </div>
        <div>
          <Typography.Text>失败重试次数</Typography.Text>
          <InputNumber
            style={{ width: '100%' }}
            value={hana.maxRetries}
            min={1}
            max={10}
            onChange={(value) => updateHanaExtraConfig({ maxRetries: Number(value ?? 3) })}
          />
        </div>
        <div>
          <Typography.Text>实例编号（可选）</Typography.Text>
          <Input
            value={hana.instanceNumber}
            placeholder="留空将根据端口自动推断（例如 30015 → 0）"
            onChange={(value) => updateHanaExtraConfig({ instanceNumber: value })}
          />
        </div>
      </>
    )
  }

  async function handleQuickCreateSubmit(value: StorageTargetPayload) {
    if (!onCreateStorageTarget) return
    setQuickCreateLoading(true)
    try {
      const created = await onCreateStorageTarget(value)
      setQuickCreateVisible(false)
      if (onStorageTargetCreated) {
        try {
          await onStorageTargetCreated()
        } catch {
          setError('存储已创建，但刷新目标列表失败。请重新加载后选择。')
          return
        }
      }
      if (!created.enabled) {
        setError('新建存储已停用，请先启用再关联。')
        return
      }
      setDraft((current) => {
        const ids = Array.from(new Set([...current.storageTargetIds, created.id]))
        return { ...current, storageTargetIds: ids, storageTargetId: ids[0] }
      })
      setError('')
    } finally {
      setQuickCreateLoading(false)
    }
  }

  async function handleQuickCreateTest(
    value: StorageTargetPayload,
    targetId?: number,
  ): Promise<StorageConnectionTestResult> {
    if (!onTestStorageTarget) return { success: false, message: '测试不可用' }
    setQuickCreateTesting(true)
    try {
      return await onTestStorageTarget(value, targetId)
    } finally {
      setQuickCreateTesting(false)
    }
  }

  function renderPolicyStep() {
    return (
      <Space direction="vertical" size={18} className="bx-task-fields">
        <div>
          <Typography.Text>存储目标</Typography.Text>
          <div className="bx-task-targets">
            <Select
              aria-label="存储目标"
              mode="multiple"
              value={draft.storageTargetIds?.length > 0 ? draft.storageTargetIds : undefined}
              placeholder="请选择存储目标（可多选）"
              options={storageTargetOptions}
              onChange={(values: number[]) =>
                updateDraft({
                  storageTargetIds: values,
                  storageTargetId: values[0] ?? 0,
                  replicationTargetIds: draft.replicationTargetIds.filter(
                    (id) => !values.includes(id),
                  ),
                })
              }
            />
            {onCreateStorageTarget && (
              <Button
                type="outline"
                icon={<IconPlus />}
                onClick={() => setQuickCreateVisible(true)}
              >
                快速新建
              </Button>
            )}
          </div>
          {usesAgent ? (
            <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 4 }}>
              远程服务器直传 S3 和 WebDAV。写入本地磁盘时请启用 Master 中转。跨公网请为 Master 配置
              HTTPS。
            </Typography.Paragraph>
          ) : null}
        </div>
        <div>
          <Typography.Text>压缩策略</Typography.Text>
          <Select
            value={draft.compression}
            options={backupCompressionOptions as unknown as { label: string; value: string }[]}
            onChange={(value) =>
              updateDraft({ compression: value as BackupTaskPayload['compression'] })
            }
          />
        </div>
        {isFileBackupTask(draft.type) && (
          <div>
            <Typography.Text>备份模式</Typography.Text>
            <Select
              value={draft.backupMode}
              options={[
                { label: '全量备份', value: 'full' },
                { label: '差异备份（仅文件、本机）', value: 'differential', disabled: usesAgent },
                { label: 'CDC 去重仓库（仅文件、本机）', value: 'repository', disabled: usesAgent },
              ]}
              onChange={(value) =>
                updateDraft(
                  value === 'repository'
                    ? {
                        backupMode: value as BackupMode,
                        replicationTargetIds: [],
                      }
                    : { backupMode: value as BackupMode },
                )
              }
            />
            {draft.backupMode === 'differential' && (
              <div style={{ marginTop: 8 }}>
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  差异备份仅打包自上次全量以来的变更，显著减小体积；超过下列天数将自动重做一次全量以控制差异链长度。恢复时自动按「全量
                  + 差异」链还原。
                </Typography.Text>
                <InputNumber
                  style={{ width: '100%', marginTop: 4 }}
                  placeholder="强制全量间隔（天）"
                  prefix="全量间隔(天)"
                  min={1}
                  value={draft.diffFullIntervalDays}
                  onChange={(value) => updateDraft({ diffFullIntervalDays: Number(value ?? 7) })}
                />
              </div>
            )}
            {draft.backupMode === 'repository' && (
              <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 8 }}>
                文件按内容边界切块并写入全局分块池；相同数据跨文件、跨快照只上传一次。新块会合并为
                pack，恢复时通过索引按需读取。当前版本采用单写者索引，因此固定在 Master
                本机执行；需要多副本时请直接多选上方存储目标。
              </Typography.Paragraph>
            )}
          </div>
        )}
        <div>
          <Typography.Text>保留天数</Typography.Text>
          <InputNumber
            style={{ width: '100%' }}
            value={draft.retentionDays}
            min={0}
            onChange={(value) => updateDraft({ retentionDays: Number(value ?? 0) })}
          />
        </div>
        <div>
          <Typography.Text>最大保留份数</Typography.Text>
          <InputNumber
            style={{ width: '100%' }}
            value={draft.maxBackups}
            min={0}
            onChange={(value) => updateDraft({ maxBackups: Number(value ?? 0) })}
          />
        </div>
        <div>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            GFS 分层保留（任一 &gt; 0 即启用，覆盖上面的天数/份数；每天/周/月/年仅保留最新一份）
          </Typography.Text>
          <Grid.Row gutter={[8, 8]} style={{ marginTop: 4 }}>
            <Grid.Col xs={12} sm={6}>
              <InputNumber
                style={{ width: '100%' }}
                placeholder="日"
                prefix="日"
                min={0}
                value={draft.keepDaily}
                onChange={(value) => updateDraft({ keepDaily: Number(value ?? 0) })}
              />
            </Grid.Col>
            <Grid.Col xs={12} sm={6}>
              <InputNumber
                style={{ width: '100%' }}
                placeholder="周"
                prefix="周"
                min={0}
                value={draft.keepWeekly}
                onChange={(value) => updateDraft({ keepWeekly: Number(value ?? 0) })}
              />
            </Grid.Col>
            <Grid.Col xs={12} sm={6}>
              <InputNumber
                style={{ width: '100%' }}
                placeholder="月"
                prefix="月"
                min={0}
                value={draft.keepMonthly}
                onChange={(value) => updateDraft({ keepMonthly: Number(value ?? 0) })}
              />
            </Grid.Col>
            <Grid.Col xs={12} sm={6}>
              <InputNumber
                style={{ width: '100%' }}
                placeholder="年"
                prefix="年"
                min={0}
                value={draft.keepYearly}
                onChange={(value) => updateDraft({ keepYearly: Number(value ?? 0) })}
              />
            </Grid.Col>
          </Grid.Row>
        </div>
        <div>
          <Typography.Text>标签（逗号分隔，用于分组与筛选）</Typography.Text>
          <Input
            maxLength={500}
            value={draft.tags}
            placeholder="例如：prod,mysql,critical"
            onChange={(value) => updateDraft({ tags: value })}
          />
        </div>
        <Space align="center" size="medium">
          <Typography.Text>备份后加密</Typography.Text>
          <Switch
            checked={draft.encrypt}
            onChange={(checked) => updateDraft({ encrypt: checked })}
          />
        </Space>

        <Divider style={{ margin: '8px 0' }} orientation="left">
          <Typography.Text type="secondary">SLA 与告警（企业合规）</Typography.Text>
        </Divider>
        <div>
          <Typography.Text>RPO 目标（小时，0=不监控）</Typography.Text>
          <InputNumber
            style={{ width: '100%' }}
            value={draft.slaHoursRpo}
            min={0}
            onChange={(value) => updateDraft({ slaHoursRpo: Number(value ?? 0) })}
          />
          <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 4 }}>
            距最近一次成功备份超过此小时数视为 SLA 违约，Dashboard 会高亮。
          </Typography.Paragraph>
        </div>
        <div>
          <Typography.Text>连续失败几次再告警</Typography.Text>
          <InputNumber
            style={{ width: '100%' }}
            value={draft.alertOnConsecutiveFails}
            min={1}
            max={20}
            onChange={(value) => updateDraft({ alertOnConsecutiveFails: Number(value ?? 1) })}
          />
          <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 4 }}>
            避免偶发失败的告警噪音。设为 1 表示每次失败都告警。
          </Typography.Paragraph>
        </div>

        <Divider style={{ margin: '8px 0' }} orientation="left">
          <Typography.Text type="secondary">维护窗口（避开业务高峰）</Typography.Text>
        </Divider>
        <div>
          <Typography.Text>允许执行的时段</Typography.Text>
          <Input
            maxLength={500}
            value={draft.maintenanceWindows}
            aria-label="允许执行的时段"
            placeholder="例如：time=22:00-06:00  或  days=sat|sun,time=00:00-23:59"
            onChange={(v) => updateDraft({ maintenanceWindows: v })}
          />
          <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 4 }}>
            留空 = 无限制。非窗口时间调度会自动跳过，手动执行会被拒绝。多段用{' '}
            <Typography.Text code>;</Typography.Text> 分隔。
          </Typography.Paragraph>
          {visible && <SchedulePreview expr={draft.cronExpr} windows={draft.maintenanceWindows} />}
        </div>

        <Divider style={{ margin: '8px 0' }} orientation="left">
          <Typography.Text type="secondary">任务依赖（工作流）</Typography.Text>
        </Divider>
        <div>
          <Typography.Text>上游任务（完成后触发本任务）</Typography.Text>
          <Select
            mode="multiple"
            style={{ width: '100%' }}
            value={draft.dependsOnTaskIds}
            placeholder="选择上游任务（留空 = 独立任务）"
            options={(allTasks ?? [])
              .filter((t) => t.id !== initialValue?.id)
              .map((t) => ({ label: t.name, value: t.id }))}
            onChange={(values: number[]) => updateDraft({ dependsOnTaskIds: values })}
            allowClear
          />
          <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 4 }}>
            上游任务全部成功后自动触发本任务。例如："DB 备份" → "归档打包"。系统会自动检测循环依赖。
          </Typography.Paragraph>
        </div>

        <Divider style={{ margin: '8px 0' }} orientation="left">
          <Typography.Text type="secondary">备份复制（3-2-1 规则）</Typography.Text>
        </Divider>
        <div>
          <Typography.Text>副本目标存储（与主存储不同）</Typography.Text>
          <Select
            mode="multiple"
            style={{ width: '100%' }}
            value={draft.replicationTargetIds}
            placeholder="选择副本目标（不选 = 不启用复制）"
            options={storageTargetOptions.filter(
              (opt) => !(draft.storageTargetIds ?? []).includes(opt.value as number),
            )}
            disabled={draft.backupMode === 'repository'}
            onChange={(values: number[]) => updateDraft({ replicationTargetIds: values })}
          />
          <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 4 }}>
            {draft.backupMode === 'repository'
              ? 'CDC 仓库包含共享 pack 与索引，不能只复制单个快照对象；请在“存储目标”中直接多选以生成完整仓库副本。'
              : '备份成功后自动镜像到副本存储。满足 3-2-1 规则：至少 2 份副本、至少 1 份异地。建议选不同 provider 的目标。'}
          </Typography.Paragraph>
        </div>

        <Divider style={{ margin: '8px 0' }} orientation="left">
          <Typography.Text type="secondary">{t('menu.verification')}</Typography.Text>
        </Divider>
        <Space align="center" size="medium">
          <Typography.Text>{t('checks.schedule')}</Typography.Text>
          <Switch
            aria-label={t('checks.schedule')}
            disabled={!canVerify && !draft.verifyEnabled}
            checked={draft.verifyEnabled}
            onChange={(checked) => updateDraft({ verifyEnabled: checked })}
          />
        </Space>
        {!canVerify && <Alert type="info" content={t('records.verifyUnsupported')} />}
        {draft.verifyEnabled && canVerify && (
          <>
            <div>
              <Typography.Text>{t('checks.cron')}</Typography.Text>
              <CronInput
                allowManual={false}
                value={draft.verifyCronExpr}
                onChange={(value) => updateDraft({ verifyCronExpr: value })}
              />
              {visible && <SchedulePreview expr={draft.verifyCronExpr} />}
              <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 4 }}>
                {t('checks.scheduleHint')}
              </Typography.Paragraph>
            </div>
            <VerificationModePicker
              taskType={draft.type}
              repository={draft.backupMode === 'repository'}
              value={draft.verifyMode}
              onChange={(verifyMode) => updateDraft({ verifyMode })}
            />
            {draft.verifyMode === 'deep' && supportsDeepMode(draft.type) && (
              <Alert type="info" content={t('checks.temporary')} />
            )}
          </>
        )}
      </Space>
    )
  }

  return (
    <Drawer
      className="bx-edit-drawer bx-task-editor"
      width="min(640px, 100vw)"
      title={
        template
          ? t(initialValue ? 'template.edit' : 'template.create')
          : initialValue
            ? '编辑备份任务'
            : '新建备份任务'
      }
      visible={visible}
      onCancel={() => {
        if (!loading) onCancel()
      }}
      maskClosable={false}
      unmountOnExit
      footer={
        <>
          {error && (
            <div className="bx-form-error" role="alert">
              {error}
            </div>
          )}
          <div className="bx-edit-actions">
            <Button disabled={loading} onClick={onCancel}>
              取消
            </Button>
            {currentStep > 0 && (
              <Button disabled={loading} onClick={() => changeStep(currentStep - 1)}>
                上一步
              </Button>
            )}
            {currentStep < 2 ? (
              <Button type="primary" onClick={() => changeStep(currentStep + 1)}>
                下一步
              </Button>
            ) : (
              <Button type="primary" loading={loading} onClick={handleSubmit}>
                {template ? t('template.save') : '保存任务'}
              </Button>
            )}
          </div>
        </>
      }
    >
      <div ref={stepHeader} className="bx-task-steps">
        <Steps current={currentStep + 1} size="small">
          <Steps.Step title="基础信息" />
          <Steps.Step title="源配置" />
          <Steps.Step title="存储与策略" />
        </Steps>
      </div>
      {currentStep === 0 ? renderBasicStep() : null}
      {currentStep === 1 ? renderSourceStep() : null}
      {currentStep === 2 ? renderPolicyStep() : null}

      {onCreateStorageTarget && (
        <StorageTargetFormDrawer
          visible={quickCreateVisible}
          loading={quickCreateLoading}
          testing={quickCreateTesting}
          initialValue={null}
          onCancel={() => setQuickCreateVisible(false)}
          onSubmit={handleQuickCreateSubmit}
          onTest={handleQuickCreateTest}
          onGoogleDriveAuth={onGoogleDriveAuth ?? (async () => {})}
        />
      )}
    </Drawer>
  )
}

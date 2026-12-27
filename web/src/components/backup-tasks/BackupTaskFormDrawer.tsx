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
import axios from 'axios'
import { useTranslation } from 'react-i18next'
import { supportsDeepMode, supportsVerification } from '../../utils/verification'
import { IconDelete, IconPlus } from '../icons'
import { useEffect, useRef, useState } from 'react'
import { resolveErrorMessage } from '../../utils/error'
import { CronInput } from '../CronInput'
import { databaseNameError } from './database-name'
import { hasDatabasePassword, sameDatabaseLogin } from './database-login'
import '../common/edit-drawer.css'
import './task-editor.css'
import { MaintenanceWindows } from './MaintenanceWindows'
import { PolicySection } from './PolicySection'
import { unavailableTargets } from './task-destinations'
import { TaskEditConflict } from './TaskEditConflict'
import { TaskProtection } from './TaskProtection'
import { SchedulePreview } from './SchedulePreview'
import type {
  StorageTargetDetail,
  StorageTargetPayload,
  StorageTargetSummary,
  StorageTester,
} from '../../types/storage-targets'
import type { BackupTaskDetail, BackupTaskPayload, BackupTaskType } from '../../types/backup-tasks'
import type { NodeSummary } from '../../types/nodes'
import { DatabasePicker } from '../common/DatabasePicker'
import { DirectoryPicker } from '../common/DirectoryPicker'
import { StorageTargetFormDrawer } from '../storage-targets/StorageTargetFormDrawer'
import { SourceServerSelector } from './SourceServerSelector'
import {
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

// 打包时按最后一级目录名写入归档。相同名称只有扫描后才能确认是否真的重叠。
function sharedArchiveRoot(paths: string[]) {
  const roots = new Set<string>()
  for (const path of paths) {
    const root = path
      .trim()
      .split('/')
      .filter((part) => part && part !== '.')
      .pop()
    if (!root || root === '..') continue
    if (roots.has(root)) return root
    roots.add(root)
  }
}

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
  onReload?: (latest: BackupTaskDetail) => void
  onCreateStorageTarget?: (value: StorageTargetPayload) => Promise<StorageTargetDetail>
  onTestStorageTarget?: StorageTester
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
  onReload,
  onCreateStorageTarget,
  onTestStorageTarget,
  onStorageTargetCreated,
}: BackupTaskFormDrawerProps) {
  const [draft, setDraft] = useState<BackupTaskPayload>(createEmptyDraft())
  const [excludePatternsText, setExcludePatternsText] = useState('')
  const [currentStep, setCurrentStep] = useState(0)
  const [error, setError] = useState('')
  const [conflict, setConflict] = useState<'review' | 'kept'>()
  const [quickCreateVisible, setQuickCreateVisible] = useState(false)
  const [quickCreateLoading, setQuickCreateLoading] = useState(false)
  const draftId = useRef<number>()
  const editorRevision = useRef(0)
  const stepHeader = useRef<HTMLDivElement>(null)
  const { t } = useTranslation()
  const nameLabel = template ? t('template.name') : t('backup.taskName')
  const hasPool = Boolean(draft.nodePoolTag?.trim())
  const usesAgent = (draft.nodeId > 0 && draft.nodeId !== localNodeId) || hasPool
  const browseNodeId = hasPool ? undefined : draft.nodeId || localNodeId
  const mysqlPitrEnabled = draft.type === 'mysql' && draft.extraConfig?.mysqlPitr === true
  const canVerify = supportsVerification(draft.type, mysqlPitrEnabled)
  const storedPassword = initialValue?.maskedFields?.includes('dbPassword')
  const keepsPassword = initialValue && storedPassword && sameDatabaseLogin(initialValue, draft)

  useEffect(() => {
    const nextRevision = editorRevision.current + 1
    setQuickCreateLoading(false)
    setQuickCreateVisible(false)
    return () => {
      editorRevision.current = nextRevision
    }
  }, [visible, initialValue?.id])

  useEffect(() => {
    if (!visible) {
      draftId.current = undefined
      return
    }
    // 快速新建存储会刷新选项，只有打开抽屉或切换任务时才初始化草稿。
    const id = initialValue?.id ?? 0
    if (draftId.current === id) return
    draftId.current = id
    setConflict(undefined)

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
      ...(initialValue.id ? { expectedUpdatedAt: initialValue.updatedAt } : {}),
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

  function updateDraft(patch: Partial<BackupTaskPayload>) {
    setError('')
    setDraft((current) => {
      const next = { ...current, ...patch }
      if (current.dbPassword && !sameDatabaseLogin(current, next)) next.dbPassword = ''
      return next
    })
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
    updateDraft({
      extraConfig: {
        ...defaultSapHanaExtraConfig(),
        ...draft.extraConfig,
        ...patch,
      },
    })
  }

  function validateStep(step: number, value: BackupTaskPayload) {
    if (step === 0) {
      if (!value.name.trim())
        return template ? t('template.nameRequired') : t('taskForm.nameRequired')
      if (hasPool && (value.type === 'sqlserver' || mysqlPitrEnabled))
        return t('taskForm.fixedRequired')
      return ''
    }
    if (step === 2) {
      if (!value.storageTargetIds || value.storageTargetIds.length === 0) {
        return t('taskForm.targetRequired')
      }
      if (unavailableTargets(value, storageTargets).length) return t('taskForm.checkTargets')
      if (value.verifyEnabled && !canVerify) return t('records.verifyUnsupported')
      if (value.verifyEnabled && !value.verifyCronExpr.trim()) return t('taskForm.verifyRequired')
      if (value.retentionDays < 0) {
        return t('taskForm.daysInvalid')
      }
      if (value.maxBackups < 0) {
        return t('taskForm.copiesInvalid')
      }
      if (value.backupMode !== 'full' && usesAgent) {
        return t('taskForm.localRequired')
      }
      if (value.backupMode === 'repository' && value.replicationTargetIds.length > 0) {
        return t('taskForm.cdcInvalid')
      }
      return ''
    }
    if (isFileBackupTask(value.type)) {
      const validPaths = (value.sourcePaths ?? []).filter((p) => p.trim())
      if (validPaths.length === 0 && !value.sourcePath.trim()) {
        return t('taskForm.pathRequired')
      }
    }
    if (isSQLiteBackupTask(value.type) && !value.dbPath.trim()) {
      return t('taskForm.sqliteRequired')
    }
    if (isDatabaseBackupTask(value.type)) {
      if (!value.dbHost.trim()) {
        return t('taskForm.hostRequired')
      }
      if (!Number.isInteger(value.dbPort) || value.dbPort <= 0 || value.dbPort > 65535) {
        return t('taskForm.portInvalid')
      }
      if (!value.dbUser.trim()) {
        return t('taskForm.userRequired')
      }
      if (!keepsPassword && !hasDatabasePassword(value.dbPassword)) {
        return t(storedPassword ? 'taskForm.replacePassword' : 'taskForm.password')
      }
      if (value.type === 'saphana' && (value.extraConfig?.backupChannels ?? 1) !== 1)
        return t('taskForm.hanaChannelsHint')
      if (!mysqlPitrEnabled) {
        const nameError = databaseNameError(value.type, value.dbName)
        if (nameError) return t(nameError)
      }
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
      if (
        onReload &&
        initialValue?.id &&
        axios.isAxiosError(cause) &&
        cause.response?.status === 409 &&
        cause.response.data?.code === 'BACKUP_TASK_CHANGED'
      ) {
        setConflict('review')
        return
      }
      setError(
        resolveErrorMessage(cause, template ? t('template.saveFailed') : t('taskForm.saveFailed')),
      )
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
              placeholder={template ? t('template.nameHint') : t('taskForm.nameHint')}
              onChange={(value) => updateDraft({ name: value })}
            />
          </div>
          <div>
            <Typography.Text>{t('backup.taskType')}</Typography.Text>
            <Select
              aria-label={t('backup.taskType')}
              value={draft.type}
              options={backupTaskTypeOptions(t)}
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
          <Typography.Text>{t('taskForm.schedule')}</Typography.Text>
          <CronInput
            value={draft.cronExpr}
            onChange={(value) => updateDraft({ cronExpr: value })}
          />
          <PolicySection
            title={t('backup.window')}
            summary={
              draft.maintenanceWindows.trim() ? t('backup.configured') : t('backup.noRetention')
            }
            initiallyOpen={!!draft.maintenanceWindows.trim()}
          >
            <MaintenanceWindows
              value={draft.maintenanceWindows}
              onChange={(maintenanceWindows) => updateDraft({ maintenanceWindows })}
            />
          </PolicySection>
          {visible && <SchedulePreview expr={draft.cronExpr} windows={draft.maintenanceWindows} />}
        </div>
        <div>
          <Typography.Text>{t('taskForm.tags')}</Typography.Text>
          <Input
            aria-label={t('taskForm.tags')}
            maxLength={500}
            value={draft.tags}
            placeholder={t('taskForm.tagExample')}
            onChange={(value) => updateDraft({ tags: value })}
          />
        </div>
        <Space align="center" size="medium">
          <Typography.Text>
            {template ? t('template.enableOnApply') : t('taskForm.enable')}
          </Typography.Text>
          <Switch
            aria-label={template ? t('template.enableOnApply') : t('taskForm.enable')}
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

  function renderDatabaseAccount() {
    return (
      <>
        <div>
          <Typography.Text>{t('backup.dbUser')}</Typography.Text>
          <Input
            aria-label={t('backup.dbUser')}
            value={draft.dbUser}
            placeholder={t('taskForm.dbUserExample')}
            onChange={(value) => updateDraft({ dbUser: value })}
          />
        </div>
        <div>
          <Typography.Text>{t('backup.dbPassword')}</Typography.Text>
          <Input.Password
            aria-label={t('backup.dbPassword')}
            autoComplete="new-password"
            value={draft.dbPassword}
            maxLength={255}
            placeholder={t(keepsPassword ? 'taskForm.keepPassword' : 'taskForm.password')}
            onChange={(value) => updateDraft({ dbPassword: value })}
          />
          {storedPassword && !keepsPassword && !draft.dbPassword && (
            <div className="bx-muted">{t('taskForm.replacePassword')}</div>
          )}
        </div>
      </>
    )
  }

  function renderSourceStep() {
    const accountLast = draft.type === 'saphana' || draft.type === 'sqlserver'
    const paths = draft.sourcePaths?.length > 0 ? draft.sourcePaths : ['']
    const sharedRoot = sharedArchiveRoot(paths)
    return (
      <Space direction="vertical" size={18} className="bx-task-fields">
        {hasPool && <Alert type="info" content={t('taskForm.poolManual')} />}
        {isFileBackupTask(draft.type) ? (
          <>
            <div>
              <Typography.Text>{t('backup.sourcePath')}</Typography.Text>
              <Space direction="vertical" size="medium" style={{ width: '100%' }}>
                {paths.map((p, index) => (
                  <Grid.Row key={index} gutter={8} align="center">
                    <Grid.Col flex="1" style={{ minWidth: 0 }}>
                      <DirectoryPicker
                        value={p}
                        placeholder={t('taskForm.pathExample', { index: index + 1 })}
                        mode="directory"
                        nodeId={browseNodeId}
                        onChange={(value) => updateSourcePath(index, value)}
                      />
                    </Grid.Col>
                    <Grid.Col flex="none">
                      <Button
                        type="text"
                        aria-label={t('taskForm.removePath', { index: index + 1 })}
                        icon={<IconDelete />}
                        status="danger"
                        disabled={paths.length <= 1}
                        onClick={() => removeSourcePath(index)}
                      />
                    </Grid.Col>
                  </Grid.Row>
                ))}
                {sharedRoot && (
                  <Alert
                    type="warning"
                    content={
                      <span role="status" style={{ overflowWrap: 'anywhere' }}>
                        {t('taskForm.sharedArchiveRoot', { name: sharedRoot })}
                      </span>
                    }
                  />
                )}
                <Button type="dashed" long icon={<IconPlus />} onClick={addSourcePath}>
                  {t('taskForm.addPath')}
                </Button>
              </Space>
            </div>
            <div>
              <Typography.Text>{t('backup.excludePatterns')}</Typography.Text>
              <Input.TextArea
                aria-label={t('backup.excludePatterns')}
                value={excludePatternsText}
                placeholder={t('taskForm.patternExample')}
                autoSize={{ minRows: 4, maxRows: 8 }}
                onChange={(value) => setExcludePatternsText(value)}
              />
            </div>
          </>
        ) : null}

        {isSQLiteBackupTask(draft.type) ? (
          <div>
            <Typography.Text>{t('taskForm.sqliteFile')}</Typography.Text>
            <DirectoryPicker
              value={draft.dbPath}
              placeholder={t('taskForm.sqliteExample')}
              mode="file"
              nodeId={browseNodeId}
              onChange={(value) => updateDraft({ dbPath: value })}
            />
          </div>
        ) : null}

        {isDatabaseBackupTask(draft.type) ? (
          <>
            <div className="bx-task-pair">
              <div>
                <Typography.Text>{t('backup.dbHost')}</Typography.Text>
                <Input
                  aria-label={t('backup.dbHost')}
                  value={draft.dbHost}
                  placeholder={t('taskForm.dbHostExample')}
                  onChange={(value) => updateDraft({ dbHost: value })}
                />
              </div>
              <div>
                <Typography.Text>{t('backup.dbPort')}</Typography.Text>
                <InputNumber
                  style={{ width: '100%' }}
                  aria-label={t('backup.dbPort')}
                  value={draft.dbPort}
                  min={1}
                  max={65535}
                  precision={0}
                  onChange={(value) => updateDraft({ dbPort: Number(value ?? 0) })}
                />
              </div>
              {!accountLast && renderDatabaseAccount()}
            </div>
            {draft.type === 'mysql' && (
              <div>
                <Typography.Text>{t('taskForm.pitr')}</Typography.Text>
                <Switch
                  aria-label={t('taskForm.pitrToggle')}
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
                    {t('taskForm.pitrPool')}
                  </Typography.Paragraph>
                )}
                {mysqlPitrEnabled && (
                  <Space direction="vertical" style={{ width: '100%', marginTop: 8 }}>
                    <Typography.Text type="secondary">
                      {t('taskForm.pitrDescription')}
                    </Typography.Text>
                    <Typography.Text type="secondary">
                      {t('taskForm.pitrRequirements')}
                    </Typography.Text>
                    <div>
                      <Typography.Text>{t('taskForm.pitrHours')}</Typography.Text>
                      <InputNumber
                        aria-label={t('taskForm.pitrHours')}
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
                    </div>
                  </Space>
                )}
              </div>
            )}
            <div>
              <Typography.Text>{t('backup.dbName')}</Typography.Text>
              {mysqlPitrEnabled ? (
                <Input aria-label={t('backup.dbName')} value={t('taskForm.pitrAll')} readOnly />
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
                  aria-label={t('backup.dbName')}
                  value={draft.dbName}
                  placeholder={t('taskForm.dbExample')}
                  onChange={(value) => updateDraft({ dbName: value })}
                />
              )}
            </div>
            {draft.type === 'mongodb' && <div className="bx-muted">{t('taskForm.mongoTools')}</div>}
            {draft.type === 'saphana' && <div className="bx-muted">{t('taskForm.hanaTenant')}</div>}
            {draft.type === 'sqlserver' ? (
              <>
                <Alert type="info" content={t('taskForm.sqlInfo')} />
                <div>
                  <Typography.Text>{t('taskForm.sqlInstance')}</Typography.Text>
                  <Input
                    aria-label={t('taskForm.sqlInstance')}
                    value={String(draft.extraConfig?.instanceName ?? '')}
                    placeholder={t('taskForm.instanceHint')}
                    onChange={(instanceName) =>
                      updateDraft({ extraConfig: { ...draft.extraConfig, instanceName } })
                    }
                  />
                  <div className="bx-muted">{t('taskForm.sqlPort')}</div>
                </div>
                <Space>
                  <Typography.Text>{t('taskForm.sqlTrust')}</Typography.Text>
                  <Switch
                    aria-label={t('backup.trustCertificate')}
                    checked={draft.extraConfig?.trustServerCertificate === true}
                    onChange={(trustServerCertificate) =>
                      updateDraft({ extraConfig: { ...draft.extraConfig, trustServerCertificate } })
                    }
                  />
                </Space>
              </>
            ) : null}
            {isSapHanaBackupTask(draft.type) ? renderSapHanaExtraFields() : null}
            {accountLast && <div className="bx-task-pair">{renderDatabaseAccount()}</div>}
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
          <Typography.Text type="secondary">{t('taskForm.hanaSettings')}</Typography.Text>
        </Divider>
        <div>
          <Space>
            <Typography.Text>{t('taskForm.hanaViaSystem')}</Typography.Text>
            <Switch
              aria-label={t('taskForm.hanaViaSystem')}
              checked={hana.viaSystemDB === true}
              onChange={(viaSystemDB) => updateHanaExtraConfig({ viaSystemDB })}
            />
          </Space>
          <div className="bx-muted">
            {t(hana.viaSystemDB ? 'taskForm.hanaViaHint' : 'taskForm.hanaDirectHint')}
          </div>
        </div>
        <div className="bx-task-pair">
          <div>
            <Typography.Text>{t('taskForm.hanaType')}</Typography.Text>
            <Select
              aria-label={t('taskForm.hanaType')}
              style={{ width: '100%' }}
              value={hana.backupType}
              options={sapHanaBackupTypeOptions(t)}
              onChange={(value) =>
                updateHanaExtraConfig({ backupType: value as SapHanaExtraConfig['backupType'] })
              }
            />
          </div>
          <div>
            <Typography.Text>{t('taskForm.hanaLevel')}</Typography.Text>
            <Select
              style={{ width: '100%' }}
              aria-label={t('taskForm.hanaLevel')}
              value={hana.backupLevel}
              options={sapHanaBackupLevelOptions(t)}
              disabled={hana.backupType === 'log'}
              onChange={(value) =>
                updateHanaExtraConfig({ backupLevel: value as SapHanaExtraConfig['backupLevel'] })
              }
            />
            {hana.backupType === 'log' ? (
              <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                {t('taskForm.hanaLevelHint')}
              </Typography.Text>
            ) : null}
          </div>
          <div>
            <Typography.Text>{t('taskForm.hanaAttempts')}</Typography.Text>
            <InputNumber
              style={{ width: '100%' }}
              aria-label={t('taskForm.hanaAttempts')}
              precision={0}
              value={hana.maxRetries}
              min={1}
              max={10}
              onChange={(value) => updateHanaExtraConfig({ maxRetries: Number(value ?? 3) })}
            />
          </div>
          <div>
            <Typography.Text>{t('taskForm.hanaInstance')}</Typography.Text>
            <Input
              aria-label={t('taskForm.hanaInstance')}
              value={hana.instanceNumber}
              placeholder={t('taskForm.hanaInstanceHint')}
              onChange={(value) => updateHanaExtraConfig({ instanceNumber: value })}
            />
            <div className="bx-muted">{t('taskForm.hanaEndpoint')}</div>
          </div>
        </div>
        {hana.backupChannels !== 1 && (
          <Alert
            type="warning"
            content={
              <>
                {t('taskForm.hanaChannelsHint')}
                <Button
                  type="text"
                  size="small"
                  onClick={() => updateHanaExtraConfig({ backupChannels: 1 })}
                >
                  {t('taskForm.hanaChannels')}
                </Button>
              </>
            }
          />
        )}
      </>
    )
  }

  async function applyCreatedTarget(
    created: StorageTargetDetail,
    revision = editorRevision.current,
  ) {
    if (revision !== editorRevision.current) return
    setQuickCreateVisible(false)
    try {
      await onStorageTargetCreated?.()
    } catch {
      if (revision === editorRevision.current) setError(t('taskForm.targetRefreshError'))
      return
    }
    if (revision !== editorRevision.current) return
    if (!created.enabled) {
      setError(t('taskForm.targetDisabled'))
      return
    }
    setDraft((current) => {
      const ids = Array.from(new Set([...current.storageTargetIds, created.id]))
      return { ...current, storageTargetIds: ids, storageTargetId: ids[0] }
    })
    setError('')
  }

  async function handleQuickCreateSubmit(value: StorageTargetPayload) {
    if (!onCreateStorageTarget) return
    const revision = editorRevision.current
    setQuickCreateLoading(true)
    try {
      await applyCreatedTarget(await onCreateStorageTarget(value), revision)
    } finally {
      if (revision === editorRevision.current) setQuickCreateLoading(false)
    }
  }

  return (
    <Drawer
      className="bx-edit-drawer bx-task-editor"
      width="min(640px, 100vw)"
      title={
        template
          ? t(initialValue ? 'template.edit' : 'template.create')
          : initialValue
            ? t('taskForm.edit')
            : t('taskForm.create')
      }
      visible={visible}
      onCancel={() => {
        if (!loading) onCancel()
      }}
      maskClosable={false}
      unmountOnExit
      footer={
        <>
          {(error || conflict === 'kept') && (
            <div className="bx-form-error" role="alert">
              {error || t('taskForm.editConflict')}
            </div>
          )}
          <div className="bx-edit-actions">
            <Button disabled={loading} onClick={onCancel}>
              {t('common.cancel')}
            </Button>
            {currentStep > 0 && (
              <Button disabled={loading} onClick={() => changeStep(currentStep - 1)}>
                {t('taskForm.previous')}
              </Button>
            )}
            {currentStep < 2 ? (
              <Button type="primary" onClick={() => changeStep(currentStep + 1)}>
                {t('taskForm.next')}
              </Button>
            ) : conflict ? (
              <Button type="primary" onClick={() => setConflict('review')}>
                {t('taskForm.reviewConflict')}
              </Button>
            ) : (
              <Button type="primary" loading={loading} onClick={handleSubmit}>
                {template ? t('template.save') : t('taskForm.save')}
              </Button>
            )}
          </div>
        </>
      }
    >
      <div ref={stepHeader} className="bx-task-steps">
        <Steps current={currentStep + 1} size="small">
          <Steps.Step title={t('taskForm.basics')} />
          <Steps.Step title={t('taskForm.source')} />
          <Steps.Step
            title={
              <>
                <span className="bx-task-policy-wide">{t('taskForm.policy')}</span>
                <span className="bx-task-policy-narrow">{t('taskForm.policyShort')}</span>
              </>
            }
          />
        </Steps>
      </div>
      {currentStep === 0 ? renderBasicStep() : null}
      {currentStep === 1 ? renderSourceStep() : null}
      {currentStep === 2 && (
        <TaskProtection
          visible={visible}
          draft={draft}
          updateDraft={updateDraft}
          taskId={template ? undefined : initialValue?.id}
          storageTargets={storageTargets}
          allTasks={allTasks}
          usesAgent={usesAgent}
          canVerify={canVerify}
          onCreateTarget={onCreateStorageTarget ? () => setQuickCreateVisible(true) : undefined}
        />
      )}

      {visible && conflict === 'review' && initialValue?.id && onReload && (
        <TaskEditConflict
          taskId={initialValue.id}
          draft={draft}
          keep={() => setConflict('kept')}
          reload={(latest) => {
            draftId.current = undefined
            setConflict(undefined)
            onReload(latest)
          }}
        />
      )}
      {onCreateStorageTarget && (
        <StorageTargetFormDrawer
          visible={quickCreateVisible}
          loading={quickCreateLoading}
          initialValue={null}
          onCancel={() => setQuickCreateVisible(false)}
          onSubmit={handleQuickCreateSubmit}
          onTest={onTestStorageTarget}
          onDriveSaved={applyCreatedTarget}
          onDriveRefresh={async () => {
            const revision = editorRevision.current
            await onStorageTargetCreated?.()
            if (revision === editorRevision.current) setQuickCreateVisible(false)
          }}
        />
      )}
    </Drawer>
  )
}

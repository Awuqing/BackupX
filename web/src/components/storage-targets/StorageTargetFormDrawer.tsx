import { Alert, Button, Drawer, Input, InputNumber, Select, Switch } from '@arco-design/web-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { DriveAuthorization } from './DriveAuthorization'
import { validDriveLink } from './drive-events'
import { startGoogleDriveAuth } from '../../services/storage-targets'
import { StorageAdvanced } from './StorageAdvanced'
import { StorageOption } from './StorageOption'
import {
  connectionReview,
  hasStoredValue,
  isMask,
  updateStorageOption,
  usesStoredValue,
} from './storage-draft'
import { resolveErrorMessage } from '../../utils/error'
import '../common/edit-drawer.css'
import './storage-form.css'
import {
  getStorageTargetFieldConfigs,
  getStorageTargetTypeLabel,
  isBuiltinType,
  buildAllTypeOptions,
} from './field-config'
import type {
  GoogleDriveAuthStartResult,
  StorageConfig,
  StorageTargetFieldConfig,
  StorageConnectionTestResult,
  StorageTester,
  StorageTargetDetail,
  StorageTargetPayload,
  StorageTargetType,
} from '../../types/storage-targets'
import {
  listRcloneBackends,
  type RcloneBackendInfo,
  type RcloneBackendOption,
} from '../../services/rclone'

interface StorageTargetFormDrawerProps {
  visible: boolean
  loading: boolean
  initialValue: StorageTargetDetail | null
  onCancel: () => void
  onSubmit: (value: StorageTargetPayload, targetId?: number) => Promise<void>
  onTest?: StorageTester
  onDriveSaved: (target: StorageTargetDetail) => Promise<void>
  onDriveRefresh: () => Promise<void>
}

function createEmptyDraft(type: StorageTargetType = 'local_disk'): StorageTargetPayload {
  return {
    name: '',
    type,
    description: '',
    enabled: true,
    config: type === 'local_disk' ? { masterRelay: true } : {},
    quotaBytes: 0,
  }
}

export function StorageTargetFormDrawer({
  visible,
  loading,
  initialValue,
  onCancel,
  onSubmit,
  onTest,
  onDriveSaved,
  onDriveRefresh,
}: StorageTargetFormDrawerProps) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState<StorageTargetPayload>(createEmptyDraft())
  const [error, setError] = useState('')
  const testRequest = useRef<AbortController>()
  const [authorizing, setAuthorizing] = useState(false)
  const [driveLink, setDriveLink] = useState<GoogleDriveAuthStartResult | null>(null)
  const [testing, setTesting] = useState(false)
  const [testResult, setTestResult] = useState<StorageConnectionTestResult | null>(null)
  const [rcloneBackends, setRcloneBackends] = useState<RcloneBackendInfo[]>([])
  const [backendsLoaded, setBackendsLoaded] = useState(false)

  const [backendError, setBackendError] = useState(false)
  const [attempt, setAttempt] = useState(0)
  const needsBackends = visible && (!initialValue || !isBuiltinType(initialValue.type))

  useEffect(() => {
    if (!needsBackends || backendsLoaded) return
    const controller = new AbortController()
    const { signal } = controller
    setBackendError(false)
    void listRcloneBackends(signal)
      .then((data) => {
        if (!signal.aborted) {
          setRcloneBackends(data)
          setBackendsLoaded(true)
        }
      })
      .catch(() => {
        if (!signal.aborted) setBackendError(true)
      })
    return () => controller.abort()
  }, [needsBackends, backendsLoaded, attempt])

  useEffect(() => () => testRequest.current?.abort(), [initialValue, visible])
  useEffect(() => {
    setTesting(false)
    setDriveLink(null)
    setAuthorizing(false)
    if (!visible || !initialValue) {
      setDraft(createEmptyDraft())
      setError('')
      setTestResult(null)
      return
    }
    setDraft({
      expectedUpdatedAt: initialValue.updatedAt || undefined,
      name: initialValue.name,
      type: initialValue.type,
      description: initialValue.description,
      enabled: initialValue.enabled,
      config: { ...initialValue.config },
      quotaBytes: initialValue.quotaBytes ?? 0,
    })
    setError('')
    setTestResult(null)
  }, [initialValue, visible])

  // 构建分类的类型选项（去重、中文标注）
  const allTypeOptions = useMemo(() => buildAllTypeOptions(rcloneBackends, t), [rcloneBackends, t])

  // 按分组聚合，用于 Select 的 OptGroup 渲染
  const groupedOptions = useMemo(() => {
    const groups: Record<string, { label: string; value: string }[]> = {}
    for (const opt of allTypeOptions) {
      if (!groups[opt.group]) groups[opt.group] = []
      groups[opt.group].push({ label: opt.label, value: opt.value })
    }
    return groups
  }, [allTypeOptions])

  // 当前类型是否为非内置（rclone 动态后端）
  const isDynamicType = !isBuiltinType(draft.type)
  const staticFields = useMemo(() => getStorageTargetFieldConfigs(draft.type, t), [draft.type, t])

  // 当前 rclone 后端的动态字段
  const dynamicBackend = useMemo(() => {
    if (!isDynamicType) return null
    return rcloneBackends.find((b) => b.name === draft.type) || null
  }, [isDynamicType, draft.type, rcloneBackends])

  const { saved, changed, pending } = connectionReview(initialValue, draft)
  const driveRequired =
    draft.type === 'google_drive' && (changed || !hasStoredValue(initialValue, 'refreshToken'))
  const needsEntry = pending.filter(
    (key) => draft.type !== 'google_drive' || key !== 'refreshToken',
  )
  const passwordKeys = isDynamicType
    ? (dynamicBackend?.options ?? [])
        .filter(
          (opt) =>
            opt.isPassword ||
            (opt.sensitive &&
              ![
                'user',
                'username',
                'host',
                'account',
                'endpoint',
                'client_id',
                'access_key_id',
              ].includes(opt.key)),
        )
        .map((opt) => opt.key)
    : staticFields.filter((field) => field.type === 'password').map((field) => field.key)

  function fieldLabel(key: string) {
    return staticFields.find((field) => field.key === key)?.label ?? key
  }
  function invalidateTest() {
    testRequest.current?.abort()
    setTesting(false)
    setTestResult(null)
    setError('')
  }
  function updateConfig(key: string, value: StorageConfig[string]) {
    invalidateTest()
    setDraft((current) => updateStorageOption(current, key, value, passwordKeys))
  }

  function validate(value: StorageTargetPayload) {
    if (!value.name.trim()) return t('storageForm.nameRequired')
    if (!value.type.trim()) return t('storageForm.typeRequired')
    if (value.type === 'ftp' && value.config.port != null) {
      const port = String(value.config.port).trim()
      if (port && (!/^\d+$/.test(port) || Number(port) < 1 || Number(port) > 65535))
        return t('storageForm.invalidPort')
    }
    if (needsEntry.length)
      return t('storageForm.reenter', {
        fields: needsEntry.map(fieldLabel).join(t('storageForm.separator')),
      })
    const fields = dynamicBackend?.options ?? staticFields
    for (const field of fields) {
      const key = field.key
      if (usesStoredValue(initialValue, value.config, key)) continue
      const v = value.config[key]
      if (isMask(v) && (('sensitive' in field && field.sensitive) || passwordKeys.includes(key)))
        return t('storageForm.reserved', { field: fieldLabel(key) })
      if (field.required && !(typeof v === 'string' ? v.trim() : v != null))
        return t('storageForm.required', { field: fieldLabel(key) })
    }
    return ''
  }

  async function handleSubmit() {
    const e = validate(draft)
    if (e) {
      setError(e)
      return
    }
    setError('')
    try {
      await onSubmit(draft, initialValue?.id)
    } catch (reason) {
      setError(resolveErrorMessage(reason))
    }
  }
  async function handleTest() {
    if (!onTest || testing || loading) return
    const e = saved ? '' : validate(draft)
    if (e) {
      setError(e)
      return
    }
    invalidateTest()
    const controller = new AbortController()
    testRequest.current = controller
    const { signal } = controller
    setTesting(true)
    try {
      const result = await onTest(draft, { targetId: initialValue?.id, saved, signal })
      if (!signal.aborted) setTestResult(result)
    } catch (reason) {
      if (!signal.aborted) setError(resolveErrorMessage(reason))
    } finally {
      if (!signal.aborted) setTesting(false)
    }
  }
  async function handleGoogleDriveAuth() {
    const e = validate(draft)
    if (e) {
      setError(e)
      return
    }
    if (loading || testing || authorizing) return
    invalidateTest()
    const controller = new AbortController()
    testRequest.current = controller
    setAuthorizing(true)
    try {
      const link = await startGoogleDriveAuth(draft, initialValue?.id, controller.signal)
      if (!controller.signal.aborted) {
        if (validDriveLink(link)) setDriveLink(link)
        else setError(t('drive.invalidLink'))
      }
    } catch (reason) {
      if (!controller.signal.aborted) setError(resolveErrorMessage(reason, t('drive.invalidLink')))
    } finally {
      if (!controller.signal.aborted) setAuthorizing(false)
    }
  }

  function renderField(field: StorageTargetFieldConfig) {
    return (
      <StorageOption
        key={field.key}
        field={field}
        config={draft.config}
        initial={initialValue}
        pending={needsEntry.includes(field.key)}
        dynamic={isDynamicType}
        onChange={updateConfig}
      />
    )
  }

  function renderDynamicOption(opt: RcloneBackendOption) {
    return renderField({
      key: opt.key,
      label: opt.key,
      required: opt.required,
      type: opt.isPassword ? 'password' : 'input',
      sensitive: opt.sensitive,
      description: opt.label,
    })
  }

  // 渲染动态字段（rclone 后端）— 必填优先，可选折叠
  function renderDynamicFields() {
    if (!dynamicBackend) {
      if (!backendsLoaded)
        return backendError ? null : (
          <span className="bx-muted" role="status">
            {t('common.loading')}
          </span>
        )
      return <Alert type="warning" content={t('storageForm.noOptions')} />
    }
    const requiredOptions = dynamicBackend.options.filter((opt) => opt.required)
    const optionalOptions = dynamicBackend.options.filter((opt) => !opt.required)

    return (
      <>
        {renderField({
          key: 'root',
          label: t('storageForm.root'),
          type: 'input',
          placeholder: t('storageForm.rootExample'),
          description: t('storageForm.rootHint'),
        })}
        {requiredOptions.map(renderDynamicOption)}
        {optionalOptions.length > 0 && (
          <StorageAdvanced
            key={draft.type}
            options={optionalOptions}
            config={draft.config}
            pending={needsEntry}
            renderOption={renderDynamicOption}
          />
        )}
      </>
    )
  }

  return (
    <Drawer
      width="min(620px, 100vw)"
      className="bx-edit-drawer"
      footer={
        driveLink ? null : (
          <>
            {error && (
              <div className="bx-form-error" role="alert">
                {error}
              </div>
            )}
            {testResult && (
              <Alert
                type={testResult.success ? 'success' : 'warning'}
                content={testResult.message}
              />
            )}
            <div className="bx-edit-actions">
              <Button onClick={onCancel} disabled={loading}>
                {t('common.cancel')}
              </Button>
              {onTest && !driveRequired && (
                <Button loading={testing} disabled={loading || authorizing} onClick={handleTest}>
                  {saved
                    ? t('storageForm.testSaved')
                    : initialValue
                      ? t('storageForm.testDraft')
                      : t('storage.testConnection')}
                </Button>
              )}
              <Button
                type="primary"
                loading={loading || authorizing}
                disabled={testing}
                onClick={driveRequired ? handleGoogleDriveAuth : handleSubmit}
              >
                {t(driveRequired ? 'drive.continue' : 'common.save')}
              </Button>
            </div>
          </>
        )
      }
      title={initialValue ? t('storageForm.edit') : t('storage.newTarget')}
      visible={visible}
      onCancel={onCancel}
      escToExit={!loading}
      maskClosable={!loading}
      closable={!loading}
      unmountOnExit
    >
      {driveLink ? (
        <DriveAuthorization
          link={driveLink}
          name={draft.name}
          targetId={initialValue?.id}
          onBack={() => setDriveLink(null)}
          onSaved={onDriveSaved}
          onRefresh={onDriveRefresh}
        />
      ) : authorizing ? (
        <div role="status">{t('drive.preparing')}</div>
      ) : (
        <div className="bx-storage-form">
          {needsBackends && backendError && (
            <Alert
              type="warning"
              content={t('storageForm.backendError')}
              action={
                <Button size="small" onClick={() => setAttempt((c) => c + 1)}>
                  {t('common.retry')}
                </Button>
              }
            />
          )}
          <section aria-label={t('storageForm.basics')}>
            <div className="bx-storage-section-head">
              <span>{t('storageForm.basics')}</span>
              <div className="bx-storage-enabled">
                <span>{t('storageForm.enabled')}</span>
                <Switch
                  aria-label={t('storageForm.enabled')}
                  checked={draft.enabled}
                  onChange={(enabled) => setDraft((c) => ({ ...c, enabled }))}
                />
              </div>
            </div>
            <div className="bx-storage-grid">
              <div className="bx-storage-input">
                <span>{t('common.name')}</span>
                <Input
                  aria-label={t('common.name')}
                  maxLength={128}
                  value={draft.name}
                  placeholder={t('storageForm.example')}
                  onChange={(v) => setDraft((c) => ({ ...c, name: v }))}
                />
              </div>

              {!initialValue && (
                <div className="bx-storage-input">
                  <span>{t('storageForm.type')}</span>
                  <Select
                    showSearch
                    aria-label={t('storageForm.type')}
                    value={draft.type || undefined}
                    placeholder={t('storageForm.search')}
                    filterOption={(input, option) => {
                      const label = String(option?.props?.children ?? option?.props?.label ?? '')
                      return [label, String(option?.props?.value ?? '')].some((text) =>
                        text.toLowerCase().includes(input.toLowerCase().trim()),
                      )
                    }}
                    onChange={(value) => {
                      const config: StorageTargetPayload['config'] =
                        value === 'local_disk' ? { masterRelay: true } : {}
                      invalidateTest()
                      setDraft((c) => ({ ...c, type: value as string, config }))
                    }}
                  >
                    {Object.entries(groupedOptions).map(([group, options]) => (
                      <Select.OptGroup key={group} label={group}>
                        {options.map((opt) => (
                          <Select.Option key={opt.value} value={opt.value}>
                            {opt.label}
                          </Select.Option>
                        ))}
                      </Select.OptGroup>
                    ))}
                  </Select>
                </div>
              )}
            </div>
          </section>
          <section aria-label={t('storageForm.settings')}>
            <div className="bx-storage-section-head">
              <span>{t('storageForm.settings')}</span>
              <span className="bx-muted">{getStorageTargetTypeLabel(draft.type, t)}</span>
            </div>
            {changed && needsEntry.length > 0 ? (
              <Alert type="warning" content={t('storageForm.credentials')} />
            ) : null}
            {isDynamicType ? (
              renderDynamicFields()
            ) : (
              <div className="bx-storage-grid bx-storage-settings">
                {staticFields.map(renderField)}
              </div>
            )}
            {draft.type === 'google_drive' && !driveRequired && (
              <Button type="outline" disabled={testing || loading} onClick={handleGoogleDriveAuth}>
                {t('storageForm.reauthorize')}
              </Button>
            )}

            <p className="bx-storage-test-note">
              {driveRequired
                ? t('drive.required')
                : initialValue
                  ? t('storageForm.editHint')
                  : t('storageForm.newHint')}
            </p>
          </section>
          <section aria-label={t('storageForm.limits')}>
            <div className="bx-storage-section-head">{t('storageForm.limits')}</div>
            <div className="bx-storage-grid">
              <div className="bx-storage-input">
                <span>{t('storageForm.quotaLabel')}</span>
                <InputNumber
                  style={{ width: '100%' }}
                  min={0}
                  aria-label={t('storageForm.quota')}
                  value={(draft.quotaBytes ?? 0) / (1024 * 1024 * 1024)}
                  onChange={(v) => {
                    const gb = Number(v ?? 0)
                    setDraft((c) => ({
                      ...c,
                      quotaBytes: gb > 0 ? Math.round(gb * 1024 * 1024 * 1024) : 0,
                    }))
                  }}
                />
                <small>{t('storageForm.quotaHint')}</small>
              </div>

              <div className="bx-storage-input">
                <span>{t('common.description')}</span>
                <Input.TextArea
                  aria-label={t('common.description')}
                  maxLength={255}
                  rows={2}
                  value={draft.description}
                  placeholder={t('storageForm.note')}
                  onChange={(v) => setDraft((c) => ({ ...c, description: v }))}
                />
              </div>
            </div>
          </section>
        </div>
      )}
    </Drawer>
  )
}

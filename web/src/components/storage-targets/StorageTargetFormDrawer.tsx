import {
  Alert,
  Button,
  Collapse,
  Divider,
  Drawer,
  Input,
  InputNumber,
  Select,
  Space,
  Switch,
  Typography,
} from '@arco-design/web-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { connectionReview, isMask, updateStorageOption, usesStoredValue } from './storage-draft'
import { resolveErrorMessage } from '../../utils/error'
import '../common/edit-drawer.css'
import {
  getStorageTargetFieldConfigs,
  getStorageTargetTypeLabel,
  isBuiltinType,
  buildAllTypeOptions,
} from './field-config'
import type {
  StorageConfig,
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
  onGoogleDriveAuth: (value: StorageTargetPayload, targetId?: number) => Promise<void>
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
  onGoogleDriveAuth,
}: StorageTargetFormDrawerProps) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState<StorageTargetPayload>(createEmptyDraft())
  const [error, setError] = useState('')
  const testRequest = useRef<AbortController>()
  const [testing, setTesting] = useState(false)
  const [testResult, setTestResult] = useState<StorageConnectionTestResult | null>(null)
  const [rcloneBackends, setRcloneBackends] = useState<RcloneBackendInfo[]>([])
  const [backendsLoaded, setBackendsLoaded] = useState(false)

  // 加载 rclone 后端列表
  useEffect(() => {
    if (visible && !backendsLoaded) {
      listRcloneBackends()
        .then((data) => {
          setRcloneBackends(data)
          setBackendsLoaded(true)
        })
        .catch(() => setBackendsLoaded(true))
    }
  }, [visible, backendsLoaded])

  useEffect(() => () => testRequest.current?.abort(), [initialValue, visible])
  useEffect(() => {
    setTesting(false)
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
      return t('storageForm.reenter', { fields: needsEntry.map(fieldLabel).join(', ') })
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
    setError('')
    try {
      await onGoogleDriveAuth(draft, initialValue?.id)
    } catch (reason) {
      setError(resolveErrorMessage(reason))
    }
  }

  // 渲染静态字段（内置类型）
  function renderStaticFields() {
    return staticFields.map((field) => {
      const value = draft.config[field.key]
      const stored = usesStoredValue(initialValue, draft.config, field.key)
      const requiredAgain = needsEntry.includes(field.key)
      const normalized = stored ? '' : (value ?? '')
      const placeholder = requiredAgain
        ? t('storageForm.changed')
        : stored
          ? t('storageForm.stored')
          : field.placeholder
      return (
        <div key={field.key}>
          <Typography.Text>
            {field.label}
            {field.required ? ' *' : ''}
          </Typography.Text>
          {field.type === 'switch' ? (
            <Space align="center" size="medium">
              <Switch
                aria-label={field.label}
                checked={Boolean(normalized)}
                onChange={(v) => updateConfig(field.key, v)}
              />
              {field.description && (
                <Typography.Text type="secondary">{field.description}</Typography.Text>
              )}
            </Space>
          ) : field.type === 'password' ? (
            <Input.Password
              autoComplete="new-password"
              aria-label={field.label}
              value={String(normalized)}
              placeholder={placeholder}
              aria-invalid={requiredAgain}
              onChange={(v) => updateConfig(field.key, v)}
            />
          ) : (
            <Input
              aria-label={field.label}
              value={String(normalized)}
              placeholder={placeholder}
              aria-invalid={requiredAgain}
              onChange={(v) => updateConfig(field.key, v)}
            />
          )}
          {field.description && field.type !== 'switch' && (
            <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 4 }}>
              {field.description}
            </Typography.Paragraph>
          )}
          {requiredAgain && <div className="bx-form-error">{t('storageForm.changed')}</div>}
        </div>
      )
    })
  }

  // 渲染单个动态字段
  function renderDynamicOption(opt: RcloneBackendOption) {
    return (
      <div key={opt.key}>
        <Typography.Text>
          {opt.key}
          {opt.required ? ' *' : ''}
        </Typography.Text>
        {opt.isPassword || opt.sensitive ? (
          <Input.Password
            aria-label={opt.key}
            value={
              usesStoredValue(initialValue, draft.config, opt.key)
                ? ''
                : String(draft.config[opt.key] ?? '')
            }
            aria-invalid={needsEntry.includes(opt.key)}
            placeholder={
              usesStoredValue(initialValue, draft.config, opt.key)
                ? t(needsEntry.includes(opt.key) ? 'storageForm.changed' : 'storageForm.stored')
                : opt.label
            }
            onChange={(v) => updateConfig(opt.key, v)}
          />
        ) : (
          <Input
            aria-label={opt.key}
            value={
              usesStoredValue(initialValue, draft.config, opt.key)
                ? ''
                : String(draft.config[opt.key] ?? '')
            }
            aria-invalid={needsEntry.includes(opt.key)}
            placeholder={
              usesStoredValue(initialValue, draft.config, opt.key)
                ? t(needsEntry.includes(opt.key) ? 'storageForm.changed' : 'storageForm.stored')
                : opt.label
            }
            onChange={(v) => updateConfig(opt.key, v)}
          />
        )}
        {opt.label && (
          <Typography.Paragraph
            type="secondary"
            style={{ marginBottom: 0, marginTop: 2, fontSize: 12 }}
            ellipsis={{ rows: 2, expandable: true }}
          >
            {opt.label}
          </Typography.Paragraph>
        )}
      </div>
    )
  }

  // 渲染动态字段（rclone 后端）— 必填优先，可选折叠
  function renderDynamicFields() {
    const requiredOptions = dynamicBackend?.options.filter((opt) => opt.required) ?? []
    const optionalOptions = dynamicBackend?.options.filter((opt) => !opt.required) ?? []

    return (
      <>
        <div>
          <Typography.Text>{t('storageForm.root')}</Typography.Text>
          <Input
            value={(draft.config.root as string) || ''}
            placeholder={t('storageForm.rootExample')}
            onChange={(v) => updateConfig('root', v)}
          />
          <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 4 }}>
            {t('storageForm.rootHint')}
          </Typography.Paragraph>
        </div>
        {requiredOptions.map(renderDynamicOption)}
        {optionalOptions.length > 0 && (
          <Collapse bordered={false} style={{ background: 'transparent' }}>
            <Collapse.Item
              header={
                <Typography.Text type="secondary">
                  {t('storageForm.advanced', { count: optionalOptions.length })}
                </Typography.Text>
              }
              name="advanced"
            >
              <Space direction="vertical" size="large" style={{ width: '100%' }}>
                {optionalOptions.map(renderDynamicOption)}
              </Space>
            </Collapse.Item>
          </Collapse>
        )}
      </>
    )
  }

  return (
    <Drawer
      width="min(560px, 100vw)"
      className="bx-edit-drawer"
      footer={
        <>
          {error && (
            <div className="bx-form-error" role="alert">
              {error}
            </div>
          )}
          {testResult && (
            <Alert type={testResult.success ? 'success' : 'warning'} content={testResult.message} />
          )}
          <div className="bx-edit-actions">
            <Button onClick={onCancel} disabled={loading}>
              {t('common.cancel')}
            </Button>
            {onTest && (
              <Button loading={testing} disabled={loading} onClick={handleTest}>
                {saved
                  ? t('storageForm.testSaved')
                  : initialValue
                    ? t('storageForm.testDraft')
                    : t('storage.testConnection')}
              </Button>
            )}
            <Button type="primary" loading={loading} disabled={testing} onClick={handleSubmit}>
              {t('common.save')}
            </Button>
          </div>
        </>
      }
      title={initialValue ? t('storageForm.edit') : t('storage.newTarget')}
      visible={visible}
      onCancel={onCancel}
      escToExit={!loading}
      maskClosable={!loading}
      closable={!loading}
      unmountOnExit
    >
      <Space direction="vertical" size="large" style={{ width: '100%' }}>
        <Alert
          type={changed && needsEntry.length ? 'warning' : 'info'}
          content={
            changed && needsEntry.length
              ? t('storageForm.credentials', { fields: needsEntry.map(fieldLabel).join(', ') })
              : initialValue
                ? t('storageForm.editHint')
                : t('storageForm.newHint')
          }
        />
        <div>
          <Typography.Text>{t('common.name')}</Typography.Text>
          <Input
            aria-label={t('common.name')}
            value={draft.name}
            placeholder={t('storageForm.example')}
            onChange={(v) => setDraft((c) => ({ ...c, name: v }))}
          />
        </div>

        <div>
          <Typography.Text>{t('storageForm.type')}</Typography.Text>
          <Select
            showSearch
            aria-label={t('storageForm.type')}
            disabled={!!initialValue}
            value={draft.type || undefined}
            placeholder={t('storageForm.search')}
            filterOption={(input, option) => {
              const label = String(option?.props?.children ?? option?.props?.label ?? '')
              return label.toLowerCase().includes(input.toLowerCase())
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

        <div>
          <Typography.Text>{t('common.description')}</Typography.Text>
          <Input.TextArea
            aria-label={t('common.description')}
            value={draft.description}
            placeholder={t('storageForm.note')}
            onChange={(v) => setDraft((c) => ({ ...c, description: v }))}
          />
        </div>
        <div>
          <Typography.Text>{t('storageForm.quotaLabel')}</Typography.Text>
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
          <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 4 }}>
            {t('storageForm.quotaHint')}
          </Typography.Paragraph>
        </div>

        <Space align="center" size="medium">
          <Typography.Text>{t('storageForm.enabled')}</Typography.Text>
          <Switch
            checked={draft.enabled}
            onChange={(v) => setDraft((c) => ({ ...c, enabled: v }))}
          />
        </Space>

        <Divider orientation="left">{t('storageForm.settings')}</Divider>

        <div>
          <Typography.Title heading={6} style={{ marginTop: 0, color: 'var(--color-text-2)' }}>
            {getStorageTargetTypeLabel(draft.type, t)}
          </Typography.Title>
          <Space direction="vertical" size="large" style={{ width: '100%' }}>
            {isDynamicType ? renderDynamicFields() : renderStaticFields()}
          </Space>
        </div>

        {draft.type === 'google_drive' && (
          <Button type="outline" onClick={handleGoogleDriveAuth}>
            {initialValue ? t('storageForm.reauthorize') : t('storageForm.authorize')}
          </Button>
        )}
      </Space>
    </Drawer>
  )
}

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
import { resolveErrorMessage } from '../../utils/error'
import '../common/edit-drawer.css'
import {
  getStorageTargetFieldConfigs,
  getStorageTargetTypeLabel,
  isBuiltinType,
  buildAllTypeOptions,
} from './field-config'
import type {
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
  const allTypeOptions = useMemo(() => buildAllTypeOptions(rcloneBackends), [rcloneBackends])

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
  const staticFields = isBuiltinType(draft.type) ? getStorageTargetFieldConfigs(draft.type) : []

  // 当前 rclone 后端的动态字段
  const dynamicBackend = useMemo(() => {
    if (!isDynamicType) return null
    return rcloneBackends.find((b) => b.name === draft.type) || null
  }, [isDynamicType, draft.type, rcloneBackends])

  const saved =
    !!initialValue &&
    draft.type === initialValue.type &&
    Object.keys(draft.config).length === Object.keys(initialValue.config).length &&
    Object.entries(draft.config).every(([key, value]) => initialValue.config[key] === value)
  function invalidateTest() {
    testRequest.current?.abort()
    setTesting(false)
    setTestResult(null)
    setError('')
  }
  function updateConfig(key: string, value: string | boolean) {
    invalidateTest()
    setDraft((c) => ({ ...c, config: { ...c.config, [key]: value } }))
  }

  function validate(value: StorageTargetPayload) {
    if (!value.name.trim()) return '请输入存储目标名称'
    if (!value.type.trim()) return '请选择存储类型'
    if (isBuiltinType(value.type)) {
      for (const field of staticFields) {
        if (!field.required || field.type === 'switch') continue
        const v = value.config[field.key]
        if (initialValue?.maskedFields?.includes(field.key) && initialValue.config[field.key] && !v)
          continue
        if (typeof v !== 'string' || !v.trim()) return `请填写${field.label}`
      }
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
      const normalized =
        typeof value === 'boolean'
          ? value
          : typeof value === 'string'
            ? value
            : field.type === 'switch'
              ? false
              : ''
      return (
        <div key={field.key}>
          <Typography.Text>
            {field.label}
            {field.required ? ' *' : ''}
          </Typography.Text>
          {field.type === 'switch' ? (
            <Space align="center" size="medium">
              <Switch checked={Boolean(normalized)} onChange={(v) => updateConfig(field.key, v)} />
              {field.description && (
                <Typography.Text type="secondary">{field.description}</Typography.Text>
              )}
            </Space>
          ) : field.type === 'password' ? (
            <Input.Password
              aria-label={field.label}
              value={String(normalized)}
              placeholder={field.placeholder}
              onChange={(v) => updateConfig(field.key, v)}
            />
          ) : (
            <Input
              aria-label={field.label}
              value={String(normalized)}
              placeholder={field.placeholder}
              onChange={(v) => updateConfig(field.key, v)}
            />
          )}
          {field.description && field.type !== 'switch' && (
            <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 4 }}>
              {field.description}
            </Typography.Paragraph>
          )}
          {initialValue?.maskedFields?.includes(field.key) &&
            initialValue.config[field.key] &&
            !draft.config[field.key] && (
              <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 4 }}>
                已存在敏感配置，留空则保持不变。
              </Typography.Paragraph>
            )}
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
        {opt.isPassword ? (
          <Input.Password
            aria-label={opt.key}
            value={(draft.config[opt.key] as string) || ''}
            placeholder={opt.label}
            onChange={(v) => updateConfig(opt.key, v)}
          />
        ) : (
          <Input
            aria-label={opt.key}
            value={(draft.config[opt.key] as string) || ''}
            placeholder={opt.label}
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
          <Typography.Text>远端路径</Typography.Text>
          <Input
            value={(draft.config.root as string) || ''}
            placeholder="如 /backups 或 bucket 名"
            onChange={(v) => updateConfig('root', v)}
          />
          <Typography.Paragraph type="secondary" style={{ marginBottom: 0, marginTop: 4 }}>
            远端根路径、桶名或挂载点，留空使用根目录
          </Typography.Paragraph>
        </div>
        {requiredOptions.map(renderDynamicOption)}
        {optionalOptions.length > 0 && (
          <Collapse bordered={false} style={{ background: 'transparent' }}>
            <Collapse.Item
              header={
                <Typography.Text type="secondary">
                  高级配置（{optionalOptions.length} 个可选项）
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
              取消
            </Button>
            {onTest && (
              <Button loading={testing} disabled={loading} onClick={handleTest}>
                {saved ? '测试已保存配置' : initialValue ? '测试当前修改' : '测试连接'}
              </Button>
            )}
            <Button type="primary" loading={loading} disabled={testing} onClick={handleSubmit}>
              保存
            </Button>
          </div>
        </>
      }
      title={initialValue ? '编辑存储目标' : '新建存储目标'}
      visible={visible}
      onCancel={onCancel}
      escToExit={!loading}
      maskClosable={!loading}
      closable={!loading}
      unmountOnExit
    >
      <Space direction="vertical" size="large" style={{ width: '100%' }}>
        <Alert
          type="info"
          content={
            initialValue
              ? '修改连接参数后可先测试草稿。测试可能创建目标目录，不会保存草稿或覆盖上次测试结果。'
              : '先测试连接，确认服务端能访问目标位置。保存后即可在备份任务中选择此目标。'
          }
        />
        <div>
          <Typography.Text>名称</Typography.Text>
          <Input
            aria-label="名称"
            value={draft.name}
            placeholder="例如：生产环境 MinIO"
            onChange={(v) => setDraft((c) => ({ ...c, name: v }))}
          />
        </div>

        <div>
          <Typography.Text>存储类型</Typography.Text>
          <Select
            showSearch
            aria-label="存储类型"
            disabled={!!initialValue}
            value={draft.type || undefined}
            placeholder="搜索存储类型..."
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
          <Typography.Text>描述</Typography.Text>
          <Input.TextArea
            aria-label="描述"
            value={draft.description}
            placeholder="可选描述"
            onChange={(v) => setDraft((c) => ({ ...c, description: v }))}
          />
        </div>
        <div>
          <Typography.Text>容量配额（GB，0 = 不限制）</Typography.Text>
          <InputNumber
            style={{ width: '100%' }}
            min={0}
            aria-label="容量配额"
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
            新备份会使累计大小超过配额时，系统将拒绝上传。
          </Typography.Paragraph>
        </div>

        <Space align="center" size="medium">
          <Typography.Text>启用</Typography.Text>
          <Switch
            checked={draft.enabled}
            onChange={(v) => setDraft((c) => ({ ...c, enabled: v }))}
          />
        </Space>

        <Divider orientation="left">环境配置</Divider>

        <div>
          <Typography.Title heading={6} style={{ marginTop: 0, color: 'var(--color-text-2)' }}>
            {getStorageTargetTypeLabel(draft.type)}
          </Typography.Title>
          <Space direction="vertical" size="large" style={{ width: '100%' }}>
            {isDynamicType ? renderDynamicFields() : renderStaticFields()}
          </Space>
        </div>

        {draft.type === 'google_drive' && (
          <Button type="outline" onClick={handleGoogleDriveAuth}>
            {initialValue ? '重新授权 Google Drive' : '发起 Google Drive 授权'}
          </Button>
        )}
      </Space>
    </Drawer>
  )
}

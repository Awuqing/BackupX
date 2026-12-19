import { Button, Checkbox, Input, Space, Spin, Typography } from '@arco-design/web-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { discoverDatabases } from '../../services/database'
import { hasDatabasePassword } from '../backup-tasks/database-login'

interface DatabasePickerProps {
  dbType: 'mysql' | 'postgresql'
  dbHost: string
  dbPort: number
  dbUser: string
  dbPassword: string
  /** 目标执行节点 ID。0 或 undefined 表示 Master 本地发现；远程节点通过 Agent 发现。 */
  nodeId?: number
  value: string
  onChange: (value: string) => void
}

export function DatabasePicker({
  dbType,
  dbHost,
  dbPort,
  dbUser,
  dbPassword,
  nodeId,
  value,
  onChange,
}: DatabasePickerProps) {
  const { t } = useTranslation()
  const request = useRef<AbortController>()
  const [databases, setDatabases] = useState<string[]>([])
  const [status, setStatus] = useState<'idle' | 'loading' | 'ready' | 'failed'>('idle')
  const loading = status === 'loading'

  useEffect(() => {
    setDatabases([])
    setStatus('idle')
    return () => {
      request.current?.abort()
      request.current = undefined
    }
  }, [nodeId, dbType, dbHost, dbPort, dbUser, dbPassword])

  const selectedDbs = value
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean)

  const canDiscover =
    dbHost.trim() &&
    Number.isInteger(dbPort) &&
    dbPort > 0 &&
    dbPort <= 65535 &&
    dbUser.trim() &&
    hasDatabasePassword(dbPassword)

  async function handleDiscover() {
    if (!canDiscover) return
    request.current?.abort()
    const controller = new AbortController()
    request.current = controller
    setStatus('loading')
    setDatabases([])
    try {
      const result = await discoverDatabases(
        {
          type: dbType,
          host: dbHost.trim(),
          port: dbPort,
          user: dbUser.trim(),
          password: dbPassword,
          nodeId: nodeId && nodeId > 0 ? nodeId : undefined,
        },
        controller.signal,
      )
      if (controller.signal.aborted) return
      setDatabases([...new Set(result)])
      setStatus('ready')
    } catch {
      if (!controller.signal.aborted) setStatus('failed')
    } finally {
      if (request.current === controller) request.current = undefined
    }
  }

  function handleToggle(db: string, checked: boolean) {
    let next: string[]
    if (checked) {
      next = [...selectedDbs, db]
    } else {
      next = selectedDbs.filter((d) => d !== db)
    }
    onChange(next.join(','))
  }

  function handleSelectAll() {
    onChange(databases.join(','))
  }

  function handleDeselectAll() {
    onChange('')
  }

  return (
    <Space direction="vertical" size="medium" style={{ width: '100%' }}>
      <Space style={{ width: '100%' }}>
        <Input
          style={{ flex: 1 }}
          value={value}
          aria-label={t('backup.dbName')}
          placeholder={t('databasePicker.placeholder')}
          onChange={onChange}
        />
        <Button
          type="outline"
          size="small"
          loading={loading}
          disabled={!canDiscover}
          onClick={handleDiscover}
        >
          {t('databasePicker.discover')}
        </Button>
      </Space>

      {!canDiscover && (
        <Typography.Text type="secondary">{t('databasePicker.required')}</Typography.Text>
      )}
      {status === 'failed' && (
        <div className="bx-form-error" role="alert">
          {t('databasePicker.failed')}
        </div>
      )}
      {status === 'ready' && !databases.length && (
        <div role="status">{t('databasePicker.empty')}</div>
      )}

      {loading && <Spin size={16} />}

      {databases.length > 0 && (
        <div
          style={{
            border: '1px solid var(--color-border-2)',
            borderRadius: 4,
            padding: '8px 12px',
            maxHeight: 200,
            overflow: 'auto',
          }}
        >
          <Space size="mini" style={{ marginBottom: 8 }}>
            <Button type="text" size="mini" onClick={handleSelectAll}>
              {t('databasePicker.selectAll')}
            </Button>
            <Button type="text" size="mini" onClick={handleDeselectAll}>
              {t('databasePicker.clear')}
            </Button>
          </Space>
          <Space direction="vertical" size={4}>
            {databases.map((db) => (
              <Checkbox
                key={db}
                checked={selectedDbs.includes(db)}
                onChange={(checked) => handleToggle(db, checked)}
              >
                {db}
              </Checkbox>
            ))}
          </Space>
        </div>
      )}
    </Space>
  )
}

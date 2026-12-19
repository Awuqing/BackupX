import { Button, Checkbox, Input, Typography } from '@arco-design/web-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { discoverDatabases } from '../../services/database'
import { databaseNameError } from '../backup-tasks/database-name'
import { hasDatabasePassword } from '../backup-tasks/database-login'
import { IconSearch } from '../icons'
import './database-picker.css'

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
  const [filter, setFilter] = useState('')
  const loading = status === 'loading'

  useEffect(() => {
    setFilter('')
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

  const selected = new Set(selectedDbs)
  const query = filter.trim().toLowerCase()
  const matches = databases.filter((name) => name.toLowerCase().includes(query))
  const selectable = matches.filter(
    (name) => name === name.trim() && !name.includes(',') && !databaseNameError(dbType, name),
  )
  const visible = new Set(selectable)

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
    setFilter('')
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

  function updateSelection(names: string[], checked: boolean) {
    const next = new Set(selected)
    for (const name of names) {
      if (checked) next.add(name)
      else next.delete(name)
    }
    onChange([...next].join(','))
  }

  return (
    <div className="bx-database-picker">
      <div className="bx-database-connection">
        <Input
          value={value}
          aria-label={t('backup.dbName')}
          placeholder={t('databasePicker.placeholder')}
          onChange={onChange}
        />
        <Button type="outline" loading={loading} disabled={!canDiscover} onClick={handleDiscover}>
          {t('databasePicker.discover')}
        </Button>
      </div>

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

      {databases.length > 0 && (
        <section className="bx-database-result" aria-label={t('databasePicker.results')}>
          <Input
            prefix={<IconSearch />}
            aria-label={t('databasePicker.filter')}
            placeholder={t('databasePicker.filter')}
            value={filter}
            onChange={setFilter}
            allowClear
          />
          <div className="bx-database-tools">
            <span role="status">
              {t('databasePicker.counts', { matches: matches.length, selected: selected.size })}
            </span>
            <Button
              type="text"
              size="mini"
              disabled={selectable.every((name) => selected.has(name))}
              onClick={() => updateSelection(selectable, true)}
            >
              {t(query ? 'databasePicker.selectMatches' : 'databasePicker.selectAll')}
            </Button>
            <Button
              type="text"
              size="mini"
              disabled={!selectable.some((name) => selected.has(name))}
              onClick={() => updateSelection(selectable, false)}
            >
              {t(query ? 'databasePicker.clearMatches' : 'databasePicker.clear')}
            </Button>
          </div>
          {matches.length !== selectable.length && (
            <Typography.Text type="secondary">{t('databasePicker.unsupported')}</Typography.Text>
          )}
          {!matches.length && (
            <Typography.Text type="secondary">{t('databasePicker.noMatches')}</Typography.Text>
          )}
          <div className="bx-database-list">
            {matches.map((name) => (
              <Checkbox
                key={name}
                disabled={!visible.has(name)}
                checked={selected.has(name)}
                onChange={(checked) => updateSelection([name], checked)}
              >
                {name}
              </Checkbox>
            ))}
          </div>
        </section>
      )}
    </div>
  )
}

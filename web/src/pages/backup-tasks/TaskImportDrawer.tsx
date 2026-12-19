import { Alert, Button, Checkbox, Drawer, Input, Tag } from '@arco-design/web-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { FilterTabs } from '../../components/common/FilterTabs'
import '../../components/common/edit-drawer.css'
import {
  importBackupTasks,
  previewTaskImport,
  type TaskImportResult,
} from '../../services/backup-tasks'
import { resolveErrorMessage } from '../../utils/error'
import {
  canImport,
  confirmTaskImport,
  matchesTaskFile,
  readTaskFile,
  TaskFileError,
  type TaskFile,
} from './task-import'
import './task-transfers.css'

function group(row: TaskImportResult) {
  return row.skipped ? 'skipped' : row.success ? 'ready' : 'failed'
}

function describe(value: unknown): string {
  if (Array.isArray(value)) return value.filter((part) => typeof part === 'string').join(', ')
  return typeof value === 'string' ? value : ''
}

interface Props {
  file: File
  close: () => void
  changed: () => void
}

export function TaskImportDrawer({ file, close, changed }: Props) {
  const { t } = useTranslation()
  const [data, setData] = useState<TaskFile>()
  const [rows, setRows] = useState<TaskImportResult[]>([])
  const [error, setError] = useState('')
  const [filter, setFilter] = useState('all')
  const [version, setVersion] = useState(0)
  const [keepActive, setKeepActive] = useState(false)
  const [passwords, setPasswords] = useState(new Map<number, string>())
  const [saving, setSaving] = useState(false)
  const [finished, setFinished] = useState(false)
  const submitting = useRef(false)
  const heading = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const controller = new AbortController()
    setPasswords(new Map())
    setKeepActive(false)
    setFinished(false)
    setFilter('all')
    setData(undefined)
    setRows([])
    setError('')
    async function preview() {
      try {
        const payload = await readTaskFile(file)
        if (controller.signal.aborted) return
        const items = await previewTaskImport(payload, controller.signal)
        if (controller.signal.aborted) return
        if (!matchesTaskFile(payload, items)) throw new TaskFileError('transfer.mismatch')
        setData(payload)
        setRows(items)
      } catch (cause) {
        if (controller.signal.aborted) return
        setError(
          cause instanceof TaskFileError
            ? t(cause.message)
            : resolveErrorMessage(cause, t('transfer.invalid')),
        )
      }
    }
    void preview()
    return () => controller.abort()
  }, [file, version, t])

  const ready = rows.filter(canImport)
  const skipped = rows.filter((row) => row.skipped).length
  const failed = rows.length - ready.length - skipped
  const enabled = ready.filter((row) => data?.tasks[row.position - 1].enabled === true).length
  const credentials = ready.filter((row) => row.needsPassword && !finished)
  const missing = credentials.filter(
    (row) =>
      !passwords.get(row.position)?.trim() || passwords.get(row.position)?.trim() === '********',
  )
  const visible =
    filter === 'credentials'
      ? credentials
      : filter === 'all'
        ? rows
        : rows.filter((row) => group(row) === filter)
  function changeFilter(value: string) {
    setFilter(value)
    heading.current?.scrollIntoView?.({ block: 'start' })
  }
  async function confirm() {
    if (submitting.current || !data || !ready.length || finished || error || missing.length) return
    submitting.current = true
    setSaving(true)
    try {
      const payload = confirmTaskImport(data, rows, passwords, !keepActive)
      const results = await importBackupTasks(payload)
      if (!matchesTaskFile(payload, results)) throw new TaskFileError('transfer.mismatch')
      let next = 0
      setRows(
        rows.map((row) => (canImport(row) ? { ...results[next++], position: row.position } : row)),
      )
      setFinished(true)
      changeFilter('all')
    } catch (cause) {
      setError(
        cause instanceof TaskFileError
          ? t(cause.message)
          : resolveErrorMessage(cause, t('transfer.error')),
      )
    } finally {
      submitting.current = false
      setSaving(false)
      setPasswords(new Map())
      changed()
    }
  }
  return (
    <Drawer
      visible
      width="min(650px, 100vw)"
      className="bx-edit-drawer"
      title={t(finished ? 'transfer.result' : 'transfer.title')}
      maskClosable={false}
      onCancel={close}
      closable={!saving}
      escToExit={!saving}
      footer={
        <>
          {error && (
            <div className="bx-form-error" role="alert">
              {error}
            </div>
          )}
          <div className="bx-edit-actions">
            {missing.length > 0 && !error && (
              <Button type="text" size="small" onClick={() => changeFilter('credentials')}>
                {t('transfer.missingCount', { count: missing.length })}
              </Button>
            )}
            <Button disabled={saving} onClick={close}>
              {t(finished ? 'transfer.done' : 'common.cancel')}
            </Button>
            {!!error || (finished && failed > 0) ? (
              <Button onClick={() => setVersion((v) => v + 1)}>{t('transfer.retry')}</Button>
            ) : (
              !finished &&
              !!data && (
                <Button
                  type="primary"
                  loading={saving}
                  disabled={!ready.length || !!missing.length}
                  onClick={() => void confirm()}
                >
                  {t('transfer.confirm', { count: ready.length })}
                </Button>
              )
            )}
          </div>
        </>
      }
    >
      <div className="bx-import-body" ref={heading}>
        <div className="bx-stack">
          <span>{file.name}</span>
          {data && (
            <span className="bx-muted">
              {t('transfer.heading', { version: data.version, count: rows.length })}
            </span>
          )}
        </div>
        {!data && !error && <div role="status">{t('transfer.checking')}</div>}
        {data && (
          <>
            {finished ? (
              <Alert
                type={failed ? 'warning' : 'success'}
                content={t('transfer.finished', { created: ready.length, skipped, failed })}
              />
            ) : (
              <>
                <span className="bx-muted">{t('transfer.review')}</span>
                {data.version === 'v1' && <Alert type="warning" content={t('transfer.legacy')} />}
                {!!ready.length && (
                  <div className="bx-stack">
                    {!!enabled && (
                      <Checkbox checked={keepActive} disabled={saving} onChange={setKeepActive}>
                        {t('transfer.schedule')}
                      </Checkbox>
                    )}
                    <span className="bx-muted">
                      {t(keepActive ? 'transfer.activeHint' : 'transfer.inactiveHint', {
                        count: enabled,
                      })}
                    </span>
                  </div>
                )}
              </>
            )}
            <FilterTabs
              label={t('transfer.status')}
              value={filter}
              onChange={changeFilter}
              options={[
                { label: t('transfer.all'), value: 'all', count: rows.length },
                {
                  label: t(finished ? 'transfer.created' : 'transfer.ready'),
                  value: 'ready',
                  count: ready.length,
                },
                { label: t('transfer.skipped'), value: 'skipped', count: skipped },
                { label: t('transfer.failed'), value: 'failed', count: failed },
                ...(credentials.length
                  ? [
                      {
                        label: t('transfer.credentials'),
                        value: 'credentials',
                        count: credentials.length,
                      },
                    ]
                  : []),
              ]}
            />
            {visible.length === 0 && <span className="bx-muted">{t('transfer.empty')}</span>}
            {visible.length > 0 && (
              <ul className="bx-task-review-list">
                {visible.map((row) => {
                  const task = data.tasks[row.position - 1]
                  const pool = describe(task.nodePoolTag)
                  const node = pool
                    ? t('transfer.pool', { name: pool })
                    : describe(task.nodeName) || t('transfer.local')
                  const source =
                    describe(task.sourcePaths) ||
                    describe(task.sourcePath) ||
                    describe(task.dbPath) ||
                    [describe(task.dbHost), describe(task.dbName)].filter(Boolean).join(' / ')
                  const targets = describe(task.storageTargetNames)
                  const replicas = describe(task.replicationTargetNames)
                  const upstream = describe(task.dependsOnTaskNames)
                  const passwordLabel = t('transfer.password', { name: row.name })
                  return (
                    <li key={row.position} className="bx-stack">
                      <div className="bx-actions">
                        {row.taskId && !saving ? (
                          <Link
                            className="bx-link"
                            to={'/backup/tasks?taskId=' + row.taskId}
                            onClick={close}
                          >
                            {row.name} · #{row.taskId}
                          </Link>
                        ) : (
                          <span>
                            {row.position}. {row.name || t('transfer.unknown')}
                          </span>
                        )}
                        <Tag
                          size="small"
                          color={
                            row.skipped
                              ? 'gray'
                              : row.success
                                ? finished
                                  ? 'green'
                                  : 'arcoblue'
                                : 'red'
                          }
                        >
                          {t('transfer.' + (finished && canImport(row) ? 'created' : group(row)))}
                        </Tag>
                      </div>
                      <span className="bx-muted">
                        {[describe(task.type), node, source].filter(Boolean).join(' · ')}
                      </span>
                      {targets && (
                        <span className="bx-muted">
                          {t('backup.storageTarget')} · {targets}
                        </span>
                      )}
                      {replicas && (
                        <span className="bx-muted">
                          {t('transfer.copyTo', { names: replicas })}
                        </span>
                      )}
                      {upstream && (
                        <span className="bx-muted">
                          {t('transfer.upstream', { names: upstream })}
                        </span>
                      )}
                      {row.error && (
                        <span className={row.skipped ? 'bx-muted' : 'bx-task-error'}>
                          {row.error}
                        </span>
                      )}
                      {!finished && row.needsPassword && !error && (
                        <Input.Password
                          aria-label={passwordLabel}
                          placeholder={t('transfer.passwordHint')}
                          maxLength={255}
                          autoComplete="new-password"
                          disabled={saving}
                          value={passwords.get(row.position) || ''}
                          onChange={(value) =>
                            setPasswords((prev) => new Map(prev).set(row.position, value))
                          }
                        />
                      )}
                    </li>
                  )
                })}
              </ul>
            )}
          </>
        )}
      </div>
    </Drawer>
  )
}

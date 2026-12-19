import { Button, Radio } from '@arco-design/web-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { listRestoreSources } from '../../services/restore-records'
import type { RestoreSource } from '../../types/restore-records'

// undefined 使用原存储，null 表示已主动切换到副本但尚未确认目标。
interface Props {
  recordId: number
  value: number | null | undefined
  onChange: (id: number | null | undefined) => void
  disabled: boolean
}

export function RestoreSourcePicker({ recordId, value, onChange, disabled }: Props) {
  const { t } = useTranslation()
  const [version, setVersion] = useState(0)
  if (value === undefined) {
    return (
      <button className="bx-link" type="button" disabled={disabled} onClick={() => onChange(null)}>
        {t('restoreSource.choose')}
      </button>
    )
  }
  return (
    <div className="bx-restore-copies">
      <div className="bx-actions">
        <button
          className="bx-link"
          type="button"
          disabled={disabled}
          onClick={() => onChange(undefined)}
        >
          {t('restoreSource.back')}
        </button>
        <Button
          size="mini"
          disabled={disabled}
          onClick={() => {
            onChange(null)
            setVersion((v) => v + 1)
          }}
        >
          {t('restoreSource.retry')}
        </Button>
      </div>
      <SourceRows
        key={recordId + '-' + version}
        recordId={recordId}
        value={value}
        onChange={onChange}
        disabled={disabled}
      />
    </div>
  )
}

function SourceRows({ recordId, value, onChange, disabled }: Props) {
  const { t } = useTranslation()
  const [rows, setRows] = useState<RestoreSource[]>()
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    const controller = new AbortController()
    void listRestoreSources(recordId, controller.signal)
      .then((result) => {
        if (!controller.signal.aborted) setRows(result)
      })
      .catch(() => {
        if (!controller.signal.aborted) setFailed(true)
      })
    return () => controller.abort()
  }, [recordId])
  if (failed)
    return (
      <span role="alert" className="bx-restore-invalid">
        {t('restoreSource.failed')}
      </span>
    )
  if (!rows) return <span role="status">{t('common.loading')}</span>
  if (!rows.length)
    return (
      <div role="status" className="bx-muted">
        {t('restoreSource.empty')}
      </div>
    )
  return (
    <>
      <Radio.Group
        aria-label={t('restoreSource.choose')}
        value={value ?? 0}
        disabled={disabled}
        direction="vertical"
        onChange={(id) => {
          if (rows.some((item) => item.targetId === id && item.selectable)) onChange(id)
        }}
      >
        {rows.map((row) => (
          <Radio key={row.targetId} value={row.targetId} disabled={disabled || !row.selectable}>
            <span className="bx-restore-copy-label" data-disabled={!row.selectable || undefined}>
              <span>
                {row.name} · #{row.targetId}
              </span>
              <span className="bx-muted">
                {t('restoreSource.coverage', { matched: row.matched, required: row.required })}
                {!row.selectable &&
                  ' · ' + t(row.enabled ? 'restoreSource.incomplete' : 'restoreSource.disabled')}
              </span>
            </span>
          </Radio>
        ))}
      </Radio.Group>
      <div className="bx-muted">{t('restoreSource.notice')}</div>
    </>
  )
}

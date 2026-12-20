import { Button, Radio } from '@arco-design/web-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { listRestoreSources } from '../../services/restore-records'
import type { RestoreSource } from '../../types/restore-records'

interface Props {
  recordId: number
  value: RestoreSource | null
  onChange: (source: RestoreSource | null | undefined) => void
  disabled: boolean
}

export function RestoreSourcePicker({ recordId, value, onChange, disabled }: Props) {
  const { t } = useTranslation()
  const [version, setVersion] = useState(0)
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
        value={value?.targetId ?? 0}
        disabled={disabled}
        direction="vertical"
        onChange={(id) => {
          const row = rows.find((item) => item.targetId === id && item.selectable)
          if (row) onChange(row)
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

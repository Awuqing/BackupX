import { Button, Checkbox, Input } from '@arco-design/web-react'
import { useId, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { IconDown, IconSearch } from '../icons'
import type { RcloneBackendOption } from '../../services/rclone'
import type { StorageConfig } from '../../types/storage-targets'

interface Props {
  options: RcloneBackendOption[]
  config: StorageConfig
  pending: string[]
  renderOption: (option: RcloneBackendOption) => ReactNode
}

export function StorageAdvanced({ options, config, pending, renderOption }: Props) {
  const { t } = useTranslation()
  const id = useId()
  const [open, setOpen] = useState(false)
  const [term, setTerm] = useState('')
  const [configured, setConfigured] = useState(false)
  const query = term.trim().toLowerCase()
  const remaining = options.filter((o) => pending.includes(o.key)).length
  // 只查字段名和说明，不匹配用户填写的账号、路径或密钥。
  const visible = options.filter(
    (o) =>
      (!configured || Object.prototype.hasOwnProperty.call(config, o.key)) &&
      (!query || o.key.toLowerCase().includes(query) || o.label?.toLowerCase().includes(query)),
  )
  return (
    <div className="bx-storage-advanced">
      <button
        type="button"
        className="bx-storage-advanced-trigger"
        aria-expanded={open}
        aria-controls={id}
        onClick={() => setOpen((v) => !v)}
      >
        <IconDown />
        <span>{t('storageForm.advanced', { count: options.length })}</span>
        {remaining > 0 && (
          <span className="bx-storage-pending">
            {t('storageForm.pendingCount', { count: remaining })}
          </span>
        )}
      </button>
      <div id={id} hidden={!open}>
        {open && (
          <div className="bx-storage-advanced-options">
            <Input
              prefix={<IconSearch />}
              allowClear
              aria-label={t('storageForm.searchKeys')}
              placeholder={t('storageForm.searchKeys')}
              value={term}
              onChange={setTerm}
            />
            <div className="bx-actions">
              <Checkbox checked={configured} onChange={setConfigured}>
                {t('storageForm.configured')}
              </Checkbox>
              <span className="bx-muted" role="status">
                {t('storageForm.matches', { count: visible.length })}
              </span>
            </div>
            {visible.length ? (
              visible.map(renderOption)
            ) : (
              <Button
                type="text"
                onClick={() => {
                  setConfigured(false)
                  setTerm('')
                }}
              >
                {t('common.reset')}
              </Button>
            )}
          </div>
        )}
      </div>
    </div>
  )
}

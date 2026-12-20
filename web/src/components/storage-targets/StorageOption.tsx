import { Checkbox, Input, Switch, Typography } from '@arco-design/web-react'
import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import type {
  StorageConfig,
  StorageTargetDetail,
  StorageTargetFieldConfig,
} from '../../types/storage-targets'
import { hasStoredValue, usesStoredValue } from './storage-draft'
import './storage-option.css'

interface Props {
  field: StorageTargetFieldConfig
  initial: StorageTargetDetail | null
  config: StorageConfig
  pending: boolean
  dynamic?: boolean
  onChange: (key: string, value: StorageConfig[string]) => void
}

export function StorageOption({ field, initial, config, pending, dynamic, onChange }: Props) {
  const { t } = useTranslation()
  const id = useId()
  const { key, label, required, type, description } = field
  const stored = usesStoredValue(initial, config, key)
  const clearing = config[key] === null
  const secret = type === 'password' || field.sensitive
  const Control = secret ? Input.Password : Input
  const placeholder = clearing
    ? t('storageForm.clearPending')
    : pending
      ? t('storageForm.changed')
      : stored
        ? t('storageForm.stored')
        : field.placeholder
  const helper = description || pending ? id + '-hint' : undefined
  return (
    <div className="bx-storage-option" data-field={key}>
      <div className="bx-storage-option-head">
        <label htmlFor={id}>
          {label}
          {required ? ' *' : ''}
        </label>
        {type === 'switch' && (
          <Switch
            id={id}
            aria-label={label}
            aria-describedby={helper}
            checked={config[key] === true}
            onChange={(v) => onChange(key, v)}
          />
        )}
      </div>
      {type !== 'switch' && (
        <Control
          id={id}
          aria-label={label}
          aria-describedby={helper}
          aria-invalid={pending}
          aria-required={required}
          disabled={clearing}
          autoComplete={secret ? 'new-password' : 'off'}
          value={stored ? '' : String(config[key] ?? '')}
          placeholder={placeholder}
          onChange={(v) => onChange(key, v)}
        />
      )}
      {helper && (
        <div id={helper} className="bx-storage-option-hint">
          {pending && <div className="bx-form-error">{t('storageForm.changed')}</div>}
          {description &&
            (dynamic ? (
              <Typography.Paragraph
                type="secondary"
                style={{ margin: 0, fontSize: 12 }}
                ellipsis={{ rows: 2, expandable: true }}
              >
                {description}
              </Typography.Paragraph>
            ) : (
              description
            ))}
        </div>
      )}
      {!required && hasStoredValue(initial, key) && (
        <Checkbox checked={clearing} onChange={(v) => onChange(key, v ? null : '')}>
          {t('storageForm.clear', { field: label })}
        </Checkbox>
      )}
    </div>
  )
}

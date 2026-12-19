import { Checkbox, Input, InputNumber } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import type { NotificationPayload, NotificationDetail } from '../../types/notifications'
import { getNotificationFieldConfigs } from './field-config'
import { storedCredential } from './subscriptions'

interface Props {
  source: NotificationDetail | null
  draft: NotificationPayload
  update: (patch: Partial<NotificationPayload>) => void
  disabled: boolean
}

export function ChannelFields({ source, draft, disabled, update }: Props) {
  const { t } = useTranslation()
  return (
    <div className="bx-channel-fields">
      {getNotificationFieldConfigs(draft.type).map((field) => {
        const { key, required } = field
        const existing = storedCredential(source, draft, key)
        const value = draft.config[key]
        const clearing = existing && value === null
        const label = t('channelField.' + key, { defaultValue: field.label })
        const change = (next: string | number | null) =>
          update({ config: { ...draft.config, [key]: next } })
        const text = value === '********' && existing ? '' : String(value ?? '')
        const placeholder = existing
          ? t('notification.keep')
          : required
            ? field.placeholder
            : t('notification.optional')
        const props = { 'aria-label': label, disabled, placeholder, onChange: change }
        return (
          <div key={key} className="bx-channel-field">
            <span>
              {label}
              {required ? ' *' : ''}
            </span>
            {field.type === 'number' ? (
              <InputNumber
                {...props}
                min={1}
                max={65535}
                precision={0}
                style={{ width: '100%' }}
                value={Number(value) || undefined}
              />
            ) : field.type === 'password' ? (
              <Input.Password
                {...props}
                autoComplete="new-password"
                disabled={disabled || clearing}
                value={text}
              />
            ) : (
              <Input {...props} value={text} />
            )}
            {existing && !required && (
              <Checkbox
                disabled={disabled}
                checked={clearing}
                onChange={(clear) => change(clear ? null : '')}
              >
                {t('notification.clearSecret', { label })}
              </Checkbox>
            )}
          </div>
        )
      })}
    </div>
  )
}

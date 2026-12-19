import { Button, Input, Tag } from '@arco-design/web-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { OTPChannel, UserInfo } from '../../services/auth'
import type { SecurityControls } from './securityActions'

interface ChannelProps extends SecurityControls {
  channel: OTPChannel
  value: string
  enabled: boolean
}

function Channel({ channel, value, enabled, disabled, request }: ChannelProps) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState(value)
  const email = channel === 'email'
  const contact = draft.trim()
  const label = t(email ? 'access.email' : 'access.phone')
  const method = t(email ? 'securityCenter.email' : 'securityCenter.sms')
  return (
    <div className="bx-security-section">
      <div className="bx-security-line">
        <span>{method}</span>
        <Tag color={enabled ? 'green' : 'gray'} bordered>
          {t(enabled ? 'common.enabled' : 'securityCenter.off')}
        </Tag>
      </div>
      <label className="bx-security-field">
        <span>{label}</span>
        <Input
          aria-label={label}
          type={email ? 'email' : 'tel'}
          autoComplete={email ? 'email' : 'tel'}
          value={draft}
          onChange={setDraft}
          maxLength={email ? 255 : 64}
          disabled={disabled}
        />
      </label>
      <div className="bx-security-actions">
        {(!enabled || value !== contact) && (
          <Button
            type="primary"
            disabled={disabled || !contact}
            onClick={() =>
              request(
                { type: 'otp', channel, enabled: true, contact },
                t('securityCenter.confirmContact', { contact }),
              )
            }
          >
            {t(enabled ? 'securityCenter.saveContact' : 'securityCenter.turnOn')}
          </Button>
        )}
        {enabled && (
          <Button
            status="danger"
            disabled={disabled}
            onClick={() =>
              request(
                { type: 'otp', channel, enabled: false, contact: '' },
                t('securityCenter.stopContact', { method }),
              )
            }
          >
            {t('securityCenter.turnOff')}
          </Button>
        )}
      </div>
    </div>
  )
}

export function OtpChannels({ user, ...controls }: SecurityControls & { user: UserInfo }) {
  const { t } = useTranslation()
  return (
    <section className="bx-security-section">
      <div className="bx-muted">{t('securityCenter.otpHint')}</div>
      <Channel
        key={'email' + user.email + user.emailOtpEnabled}
        channel="email"
        value={user.email ?? ''}
        enabled={!!user.emailOtpEnabled}
        {...controls}
      />
      <Channel
        key={'sms' + user.phone + user.smsOtpEnabled}
        channel="sms"
        value={user.phone ?? ''}
        enabled={!!user.smsOtpEnabled}
        {...controls}
      />
    </section>
  )
}

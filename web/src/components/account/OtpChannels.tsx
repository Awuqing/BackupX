import { Button, Input, Tag } from '@arco-design/web-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useLiveQuery } from '../../hooks/useLiveQuery'
import { listNotifications } from '../../services/notifications'
import type { OTPChannel, UserInfo } from '../../services/auth'
import type { SecurityControls } from './securityActions'

const noEvents = new Set<string>()
const loadDelivery = async (_: null, signal: AbortSignal) => {
  const items = await listNotifications(signal)
  return items.filter((item) => item.enabled && item.loginOtp).map((item) => item.type)
}

interface ChannelProps extends SecurityControls {
  assigned?: boolean
  channel: OTPChannel
  value: string
  enabled: boolean
}

function Channel({ channel, value, enabled, disabled, request, assigned }: ChannelProps) {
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
      {assigned === false && (
        <div role="status" className="bx-muted">
          {t('securityCenter.unassigned', { method })}
        </div>
      )}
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
            disabled={disabled || !contact || !assigned}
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
  const { result, loading, error, refresh } = useLiveQuery(
    null,
    loadDelivery,
    noEvents,
    t('securityCenter.deliveryFailed'),
  )
  return (
    <section className="bx-security-section">
      <div className="bx-muted">{t('securityCenter.otpHint')}</div>
      {loading && !result && <span role="status">{t('common.loading')}</span>}
      {error && (
        <div role="alert" className="bx-security-line">
          <span>{error}</span>
          <Button onClick={refresh} disabled={controls.disabled}>
            {t('common.retry')}
          </Button>
        </div>
      )}
      <Channel
        key={'email' + user.email + user.emailOtpEnabled}
        channel="email"
        assigned={result?.includes('email')}
        value={user.email ?? ''}
        enabled={!!user.emailOtpEnabled}
        {...controls}
      />
      <Channel
        key={'sms' + user.phone + user.smsOtpEnabled}
        channel="sms"
        assigned={result?.includes('webhook')}
        value={user.phone ?? ''}
        enabled={!!user.smsOtpEnabled}
        {...controls}
      />
    </section>
  )
}

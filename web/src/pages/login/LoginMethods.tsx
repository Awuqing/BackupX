import { Alert, Button, Checkbox, Form, Input, Space } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { IconSafe } from '../../components/icons'
import type { LoginChallenge, OTPChannel } from '../../services/auth'

export function acceptsCode(methods: LoginChallenge) {
  return methods.totp || methods.email || methods.sms
}

interface Props {
  methods: LoginChallenge
  busy: boolean
  action: string
  send: (channel: OTPChannel) => void
  usePasskey: () => void
}

export function LoginMethods({ methods, busy, action, send, usePasskey }: Props) {
  const { t } = useTranslation()
  const input = acceptsCode(methods)
  const notConfigured = !methods.passkey && !input
  const label = t(methods.totp ? 'auth.mfaCode' : 'auth.deliveredLabel')
  const delivery = methods.email || methods.sms
  return (
    <>
      {(methods.deliveryUnavailable || notConfigured) && (
        <Alert
          type="warning"
          style={{ marginBottom: 12 }}
          content={t(methods.deliveryUnavailable ? 'auth.noDelivery' : 'auth.noMethod')}
        />
      )}
      {!input && methods.passkey && (
        <div role="status" className="bx-muted">
          {t('auth.passkeyHint')}
        </div>
      )}
      {input && (
        <Form.Item
          field="twoFactorCode"
          label={label}
          rules={[
            { required: true, message: t('auth.validation.mfaRequired') },
            { minLength: 6, maxLength: 32, message: t('auth.validation.mfaLength') },
          ]}
        >
          <Input
            autoFocus
            aria-label={label}
            autoComplete="one-time-code"
            placeholder={t(
              methods.totp
                ? delivery
                  ? 'auth.mfaCodePlaceholder'
                  : 'auth.authenticatorHint'
                : 'auth.deliveredHint',
            )}
            prefix={<IconSafe />}
            size="large"
            maxLength={32}
          />
        </Form.Item>
      )}
      {input && (delivery || methods.passkey) && (
        <Space wrap style={{ marginTop: -8, marginBottom: 8 }}>
          {methods.email && (
            <Button disabled={busy} loading={action === 'email'} onClick={() => send('email')}>
              {t('auth.sendEmailCode')}
            </Button>
          )}
          {methods.sms && (
            <Button disabled={busy} loading={action === 'sms'} onClick={() => send('sms')}>
              {t('auth.sendSmsCode')}
            </Button>
          )}
          {methods.passkey && (
            <Button disabled={busy} loading={action === 'webauthn'} onClick={usePasskey}>
              {t('auth.usePasskey')}
            </Button>
          )}
        </Space>
      )}
      {!notConfigured && (
        <Form.Item field="rememberDevice" triggerPropName="checked">
          <Checkbox disabled={busy}>{t('auth.trustDevice')}</Checkbox>
        </Form.Item>
      )}
    </>
  )
}

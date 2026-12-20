import { Alert, Button, Input, Tag } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import type { TwoFactorSetupResult, UserInfo } from '../../services/auth'
import type { SecurityControls } from './securityActions'

interface Props extends SecurityControls {
  user: UserInfo
  setup?: TwoFactorSetupResult
  code: string
  updateCode: (value: string) => void
  cancelSetup: () => void
}

export function AuthenticatorPanel({
  user,
  setup,
  code,
  updateCode,
  cancelSetup,
  disabled,
  request,
}: Props) {
  const { t } = useTranslation()
  const enabled = user.twoFactorEnabled
  const remaining = user.twoFactorRecoveryCodesRemaining ?? 0
  return (
    <section className="bx-security-section">
      <div className="bx-security-line">
        <span>{t('securityCenter.totp')}</span>
        <Tag color={enabled ? 'green' : 'gray'} bordered>
          {t(enabled ? 'common.enabled' : 'securityCenter.off')}
        </Tag>
      </div>
      <div className="bx-muted">
        {t(setup ? 'securityCenter.scan' : 'securityCenter.description')}
      </div>
      {setup && (
        <div className="bx-security-qr">
          <img src={setup.qrCodeDataUrl} width="160" height="160" alt={t('securityCenter.qr')} />
          <div className="bx-security-field">
            <span>{t('securityCenter.secret')}</span>
            <span className="bx-security-secret">{setup.secret}</span>
          </div>
        </div>
      )}
      {enabled && (
        <Alert
          type={remaining ? 'info' : 'warning'}
          content={t(remaining ? 'securityCenter.remaining' : 'securityCenter.exhausted', {
            count: remaining,
          })}
        />
      )}
      {(enabled || setup) && (
        <label className="bx-security-field">
          <span>{t('securityCenter.code')}</span>
          <Input
            aria-label={t('securityCenter.code')}
            autoComplete="one-time-code"
            inputMode="numeric"
            value={code}
            disabled={disabled}
            onChange={(value) => updateCode(value.replace(/\s/g, ''))}
            maxLength={10}
          />
        </label>
      )}
      <div className="bx-security-actions">
        {enabled ? (
          <>
            <Button
              disabled={disabled}
              onClick={() => request({ type: 'regenerate' }, t('securityCenter.replaceHint'))}
            >
              {t('securityCenter.regenerate')}
            </Button>
            <Button
              disabled={disabled}
              status="danger"
              onClick={() => request({ type: 'disable' }, t('securityCenter.disableHint'))}
            >
              {t('securityCenter.disable')}
            </Button>
          </>
        ) : (
          <>
            <Button
              disabled={disabled}
              type="primary"
              onClick={() => request({ type: setup ? 'enable' : 'prepare' })}
            >
              {t(setup ? 'securityCenter.enable' : 'securityCenter.prepare')}
            </Button>
            {setup && (
              <Button disabled={disabled} onClick={cancelSetup}>
                {t('common.cancel')}
              </Button>
            )}
          </>
        )}
      </div>
    </section>
  )
}

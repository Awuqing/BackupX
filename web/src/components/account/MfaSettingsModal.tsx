import { Button, Drawer, Input, Message } from '@arco-design/web-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { TwoFactorSetupResult, UserInfo } from '../../services/auth'
import { useAuthStore } from '../../stores/auth'
import { resolveErrorMessage } from '../../utils/error'
import { FilterTabs } from '../common/FilterTabs'
import { AuthenticatorPanel } from './AuthenticatorPanel'
import { OtpChannels } from './OtpChannels'
import { RecoveryCodes } from './RecoveryCodes'
import { SecurityDevices } from './SecurityDevices'
import { runSecurityAction, type SecurityAction } from './securityActions'
import '../common/edit-drawer.css'
import './account-security.css'

interface MfaSettingsModalProps {
  user: UserInfo
  onClose: () => void
}

export function MfaSettingsModal({ user, onClose }: MfaSettingsModalProps) {
  const { t } = useTranslation()
  const [view, setView] = useState('authenticator')
  const [password, setPassword] = useState('')
  const [code, setCode] = useState('')
  const [setup, setSetup] = useState<TwoFactorSetupResult>()
  const [codes, setCodes] = useState<string[]>([])
  const [revision, setRevision] = useState(0)
  const [pending, setPending] = useState<{ action: SecurityAction; text: string }>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const inFlight = useRef(false)
  const mounted = useRef(false)
  const [session] = useState(() => useAuthStore.getState().token)
  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])
  function active() {
    const state = useAuthStore.getState()
    return mounted.current && state.token === session && state.user?.id === user.id
  }
  function reset() {
    setPassword('')
    setCode('')
    setError('')
    setPending(undefined)
    setSetup(undefined)
  }
  async function submit(action: SecurityAction) {
    if (inFlight.current || !active()) return
    inFlight.current = true
    setBusy(true)
    setError('')
    setPending(undefined)
    try {
      const result = await runSecurityAction(action, password, code, active)
      if (!active()) return
      const state = useAuthStore.getState()
      if (result.user) state.setUser(result.user)
      if (result.trustedDeviceCount !== undefined && state.user)
        state.setUser({ ...state.user, trustedDeviceCount: result.trustedDeviceCount })
      reset()
      setSetup(result.setup)
      setCodes(result.recoveryCodes ?? [])
      setRevision((value) => value + 1)
      if (!result.setup && !result.recoveryCodes) Message.success(t('securityCenter.changed'))
    } catch (reason) {
      if (active()) setError(resolveErrorMessage(reason, t('securityCenter.failed')))
    } finally {
      inFlight.current = false
      if (mounted.current) setBusy(false)
    }
  }
  const disabled = busy || !!pending
  function request(action: SecurityAction, confirmation?: string) {
    if (disabled || inFlight.current) return
    if (action.type !== 'enable' && !password) return setError(t('securityCenter.required'))
    if (['enable', 'disable', 'regenerate'].includes(action.type) && !/^\d{6}$/.test(code))
      return setError(t('securityCenter.invalidCode'))
    setError('')
    if (confirmation) setPending({ action, text: confirmation })
    else void submit(action)
  }
  const canClose = !busy && codes.length === 0
  const footer = codes.length ? null : (
    <>
      {error && (
        <div className="bx-form-error" role="alert">
          {error}
        </div>
      )}
      {pending && (
        <div role="alert" className="bx-security-confirm">
          {pending.text}
        </div>
      )}
      <div className="bx-edit-actions">
        {pending ? (
          <>
            <Button onClick={() => setPending(undefined)}>{t('common.cancel')}</Button>
            <Button type="primary" onClick={() => void submit(pending.action)}>
              {t('securityCenter.proceed')}
            </Button>
          </>
        ) : (
          <Button disabled={busy} loading={busy} onClick={onClose}>
            {t('securityCenter.close')}
          </Button>
        )}
      </div>
    </>
  )
  return (
    <Drawer
      title={t('menu.security')}
      visible
      width="min(560px,100vw)"
      className="bx-edit-drawer"
      maskClosable={false}
      closable={canClose}
      escToExit={canClose}
      onCancel={() => {
        if (canClose) onClose()
      }}
      footer={footer}
    >
      {codes.length ? (
        <RecoveryCodes codes={codes} done={onClose} />
      ) : (
        <div className="bx-security" aria-busy={busy}>
          {!setup && (
            <>
              <FilterTabs
                label={t('menu.security')}
                value={view}
                wrap
                disabled={disabled}
                options={[
                  { value: 'authenticator', label: t('securityCenter.authenticator') },
                  {
                    value: 'passkeys',
                    label: t('securityCenter.passkeys'),
                    count: user.webAuthnCredentialCount,
                  },
                  { value: 'otp', label: t('securityCenter.otp') },
                  {
                    value: 'devices',
                    label: t('securityCenter.devices'),
                    count: user.trustedDeviceCount,
                  },
                ]}
                onChange={(value) => {
                  if (value !== view) {
                    reset()
                    setView(value)
                  }
                }}
              />
              <label className="bx-security-field">
                <span>{t('securityCenter.password')}</span>
                <Input.Password
                  autoComplete="current-password"
                  aria-label={t('securityCenter.password')}
                  disabled={disabled}
                  value={password}
                  onChange={(value) => {
                    setError('')
                    setPassword(value)
                  }}
                />
              </label>
            </>
          )}
          {view === 'authenticator' && (
            <AuthenticatorPanel
              user={user}
              disabled={disabled}
              request={request}
              setup={setup}
              code={code}
              updateCode={(value) => {
                setError('')
                setCode(value)
              }}
              cancelSetup={reset}
            />
          )}
          {view === 'otp' && <OtpChannels user={user} disabled={disabled} request={request} />}
          {(view === 'devices' || view === 'passkeys') && (
            <SecurityDevices key={revision} view={view} disabled={disabled} request={request} />
          )}
        </div>
      )}
    </Drawer>
  )
}

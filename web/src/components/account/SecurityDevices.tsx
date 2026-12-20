import { Button, Tag } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { useLiveQuery } from '../../hooks/useLiveQuery'
import {
  listTrustedDevices,
  listWebAuthnCredentials,
  type TrustedDevice,
  type WebAuthnCredential,
} from '../../services/auth'
import { formatDateTime } from '../../utils/format'
import type { SecurityControls } from './securityActions'

type View = 'devices' | 'passkeys'
const noEvents = new Set<string>()

async function load(
  view: View,
  signal: AbortSignal,
): Promise<Array<TrustedDevice | WebAuthnCredential>> {
  return view === 'devices' ? listTrustedDevices(signal) : listWebAuthnCredentials(signal)
}

export function SecurityDevices({ view, request, disabled }: SecurityControls & { view: View }) {
  const { t } = useTranslation()
  const { result, loading, error, refresh } = useLiveQuery(
    view,
    load,
    noEvents,
    t('securityCenter.loadFailed'),
  )
  const passkeys = view === 'passkeys'
  return (
    <section className="bx-security-section">
      <div className="bx-muted">
        {t(passkeys ? 'securityCenter.passkeyHint' : 'securityCenter.deviceHint')}
      </div>
      {passkeys && (
        <div>
          <Button type="primary" disabled={disabled} onClick={() => request({ type: 'register' })}>
            {t('securityCenter.register')}
          </Button>
        </div>
      )}
      {loading && !result && <div role="status">{t('common.loading')}</div>}
      {error && (
        <div className="bx-security-line" role="alert">
          <span>{error}</span>
          <Button disabled={disabled} onClick={refresh}>
            {t('common.retry')}
          </Button>
        </div>
      )}
      {result?.length === 0 && (
        <div className="bx-muted">
          {t(passkeys ? 'securityCenter.noneRegistered' : 'securityCenter.noDevices')}
        </div>
      )}
      {result?.map((item) => {
        const device = 'expiresAt' in item ? item : undefined
        const name = item.name || t('common.unknown')
        return (
          <div className="bx-security-row" key={item.id}>
            <div className="bx-security-field">
              <div>
                {name} {device?.current && <Tag color="blue">{t('securityCenter.current')}</Tag>}
              </div>
              <div className="bx-muted">
                {t(item.lastUsedAt ? 'securityCenter.lastUsed' : 'securityCenter.created', {
                  time: formatDateTime(item.lastUsedAt || item.createdAt),
                })}
              </div>
              {device && (
                <div className="bx-muted">
                  {device.lastIp && device.lastIp + ' · '}
                  {t('securityCenter.expires', { time: formatDateTime(device.expiresAt) })}
                </div>
              )}
            </div>
            <Button
              status="danger"
              disabled={disabled || loading}
              onClick={() =>
                device
                  ? request(
                      { type: 'revoke', id: item.id, remaining: result.length - 1 },
                      t('securityCenter.removeDevice', { name }),
                    )
                  : request(
                      { type: 'deleteKey', id: item.id },
                      t('securityCenter.removeCredential', { name }),
                    )
              }
            >
              {t(device ? 'securityCenter.revoke' : 'securityCenter.deleteKey')}
            </Button>
          </div>
        )
      })}
    </section>
  )
}

import { Alert, Button, Drawer, Input, Message, Tag } from '@arco-design/web-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { FilterTabs } from '../../components/common/FilterTabs'
import { setLoginDelivery } from '../../services/notifications'
import type { NotificationSummary } from '../../types/notifications'
import { resolveErrorMessage } from '../../utils/error'
import '../../components/common/edit-drawer.css'

interface Props {
  channels: NotificationSummary[]
  close: () => void
  saved: () => void
}

// 打开后保持候选列表和版本不变，后台刷新不能替换管理员正在确认的接收方。
export function LoginDeliveryDrawer({ channels, close, saved }: Props) {
  const { t } = useTranslation()
  const [kind, setKind] = useState('email')
  const [selected, setSelected] = useState<number>()
  const [remove, setRemove] = useState(false)
  const [endpoint, setEndpoint] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const sms = kind === 'webhook'
  const items = channels.filter((item) => item.type === kind && item.enabled)
  const current = items.find((item) => item.loginOtp)
  const target = remove ? current : items.find((item) => item.id === selected && !item.loginOtp)
  const label = t(sms ? 'loginDelivery.endpoint' : 'loginDelivery.smtp')
  function change(id?: number, clearing = false) {
    setRemove(clearing)
    setSelected(id)
    setEndpoint('')
    setError('')
  }
  async function submit() {
    if (busy || !target || (!remove && !endpoint.trim())) return
    setBusy(true)
    setError('')
    try {
      await setLoginDelivery(target.id, {
        previousId: current?.id ?? 0,
        enabled: !remove,
        expectedUpdatedAt: target.updatedAt,
        ...(!remove ? { endpoint: endpoint.trim() } : {}),
      })
      Message.success(t('loginDelivery.saved'))
      saved()
    } catch (reason) {
      setError(resolveErrorMessage(reason, t('loginDelivery.failed')))
    } finally {
      setBusy(false)
    }
  }
  return (
    <Drawer
      title={t('loginDelivery.title')}
      visible
      className="bx-edit-drawer"
      width="min(540px,100vw)"
      maskClosable={false}
      closable={!busy}
      escToExit={!busy}
      onCancel={close}
      footer={
        <>
          {error && (
            <div role="alert" className="bx-form-error">
              {error}
            </div>
          )}
          <div className="bx-edit-actions">
            <Button disabled={busy} onClick={close}>
              {t('common.cancel')}
            </Button>
            <Button
              type="primary"
              status={remove ? 'danger' : undefined}
              loading={busy}
              disabled={!target || (!remove && !endpoint.trim())}
              onClick={submit}
            >
              {t(
                remove
                  ? 'loginDelivery.confirmRemove'
                  : current
                    ? 'loginDelivery.replace'
                    : 'loginDelivery.assign',
              )}
            </Button>
          </div>
        </>
      }
    >
      <div className="bx-login-delivery">
        <div className="bx-muted">{t('loginDelivery.intro')}</div>
        <FilterTabs
          value={kind}
          label={t('loginDelivery.title')}
          disabled={busy}
          options={[
            { label: t('loginDelivery.email'), value: 'email' },
            { label: t('loginDelivery.sms'), value: 'webhook' },
          ]}
          onChange={(value) => {
            if (kind !== value) {
              setKind(value)
              change()
            }
          }}
        />
        <div className="bx-actions">
          <span>{t('loginDelivery.current')}</span>
          <span>{current ? '#' + current.id + ' · ' + current.name : t('loginDelivery.none')}</span>
          {current && (
            <Button
              status="danger"
              size="small"
              disabled={busy}
              onClick={() => change(undefined, !remove)}
            >
              {t(remove ? 'common.cancel' : 'loginDelivery.remove')}
            </Button>
          )}
        </div>
        {remove ? (
          <Alert type="warning" content={t('loginDelivery.removeHint')} />
        ) : (
          <>
            <Alert
              type={sms ? 'warning' : 'info'}
              content={t(sms ? 'loginDelivery.smsHint' : 'loginDelivery.emailHint')}
            />
            {items.length === 0 ? (
              <div className="bx-muted">
                {t(sms ? 'loginDelivery.emptySms' : 'loginDelivery.emptyEmail')}
              </div>
            ) : (
              <div role="radiogroup" aria-label={t('loginDelivery.choose')}>
                {items.map((item) => (
                  <label key={item.id} className="bx-login-route">
                    <input
                      type="radio"
                      name="otp-delivery"
                      disabled={item.loginOtp || busy}
                      checked={(selected ?? current?.id) === item.id}
                      onChange={() => change(item.id)}
                    />
                    <span>
                      #{item.id} · {item.name}
                    </span>
                    {item.loginOtp && <Tag color="green">{t('loginDelivery.current')}</Tag>}
                  </label>
                ))}
              </div>
            )}
            {target && (
              <label className="bx-stack">
                <span>{label}</span>
                {sms ? (
                  <Input.Password
                    aria-label={label}
                    autoComplete="off"
                    disabled={busy}
                    value={endpoint}
                    onChange={setEndpoint}
                    placeholder="https://sms.example.org/…"
                  />
                ) : (
                  <Input
                    aria-label={label}
                    autoComplete="off"
                    disabled={busy}
                    value={endpoint}
                    onChange={setEndpoint}
                    placeholder="smtp.example.org:465"
                  />
                )}
                <span className="bx-muted">{t('loginDelivery.confirmTarget')}</span>
              </label>
            )}
          </>
        )}
      </div>
    </Drawer>
  )
}

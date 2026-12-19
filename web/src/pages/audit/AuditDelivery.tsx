import { Alert, Button, Checkbox, Drawer, Input, Message, Tag } from '@arco-design/web-react'
import axios from 'axios'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { FilterTabs } from '../../components/common/FilterTabs'
import { IconNotification } from '../../components/icons'
import {
  fetchAuditWebhook,
  updateAuditWebhook,
  type AuditWebhookStatus,
  type AuditWebhookUpdate,
} from '../../services/audit'
import { useAuthStore } from '../../stores/auth'
import { formatUtcTime } from '../../utils/format'
import { isAdmin } from '../../utils/permissions'
import '../../components/common/edit-drawer.css'
import './audit-delivery.css'

function validAddress(raw: string) {
  if (!/^https?:\/\/[^/?#]/i.test(raw) || /[\s#\\]/.test(raw)) return false
  try {
    const url = new URL(raw)
    return !!url.hostname && !url.username && !url.password && url.port !== '0'
  } catch {
    return false
  }
}

export function AuditDelivery() {
  const { t } = useTranslation()
  const admin = isAdmin(useAuthStore((state) => state.user))
  const token = useAuthStore((state) => state.token)
  const [session, setSession] = useState<string>()
  if (!admin) return null
  return (
    <>
      <Button
        aria-label={t('auditDelivery.title')}
        icon={<IconNotification />}
        onClick={() => setSession(token)}
      >
        <span className="bx-audit-wide">{t('auditDelivery.title')}</span>
        <span className="bx-audit-short bx-audit-after-icon">{t('auditDelivery.action')}</span>
      </Button>
      {session === token && (
        <DeliveryDrawer session={session} close={() => setSession(undefined)} />
      )}
    </>
  )
}

function DeliveryDrawer({ session, close }: { session: string; close: () => void }) {
  const { t } = useTranslation()
  const [reload, setReload] = useState(0)
  const [status, setStatus] = useState<AuditWebhookStatus>()
  const [problem, setProblem] = useState<'failed' | 'changed'>()
  const [disable, setDisable] = useState(false)
  const [address, setAddress] = useState('')
  const [signed, setSigned] = useState(true)
  const [secret, setSecret] = useState('')
  const [confirmed, setConfirmed] = useState(false)
  const [saving, setSaving] = useState(false)
  const [saveFailed, setSaveFailed] = useState(false)
  useEffect(() => {
    const controller = new AbortController()
    void fetchAuditWebhook(controller.signal)
      .then((result) => {
        if (controller.signal.aborted) return
        if (!result?.revision) setProblem('failed')
        else setStatus(result)
      })
      .catch(() => {
        if (!controller.signal.aborted) setProblem('failed')
      })
    return () => controller.abort()
  }, [reload])

  const url = address.trim()
  const valid = validAddress(url)
  const canClear = !!(status?.enabled || status?.unavailable)
  const ready =
    status &&
    !saving &&
    confirmed &&
    (disable ? canClear : valid && (!signed || (!!secret.trim() && secret.trim() !== '********')))

  function resetConfirmation() {
    setConfirmed(false)
    setSaveFailed(false)
  }
  function switchMode(stopping: boolean) {
    if (stopping === disable) return
    setDisable(stopping)
    setAddress('')
    setSecret('')
    setSigned(true)
    resetConfirmation()
  }
  async function save() {
    if (!ready || !status || session !== useAuthStore.getState().token) return
    const expectedRevision = status.revision
    const input: AuditWebhookUpdate = disable
      ? { expectedRevision, mode: 'disabled' }
      : signed
        ? { expectedRevision, mode: 'signed', url, secret: secret.trim() }
        : { expectedRevision, mode: 'unsigned', url }
    setSaving(true)
    setSaveFailed(false)
    try {
      await updateAuditWebhook(input)
      if (session !== useAuthStore.getState().token) return
      Message.success(t('auditDelivery.saved'))
      close()
    } catch (error) {
      if (session !== useAuthStore.getState().token) return
      setSaving(false)
      setConfirmed(false)
      if (axios.isAxiosError(error) && error.response?.status === 409) {
        setAddress('')
        setSecret('')
        setStatus(undefined)
        setSigned(true)
        setDisable(false)
        setProblem('changed')
      } else {
        setSaveFailed(true)
      }
    }
  }

  return (
    <Drawer
      visible
      title={t('auditDelivery.title')}
      className="bx-edit-drawer"
      width="min(520px, 100vw)"
      maskClosable={false}
      closable={!saving}
      escToExit={!saving}
      onCancel={close}
      footer={
        <>
          {saveFailed && (
            <div role="alert" className="bx-form-error">
              {t('auditDelivery.saveFailed')}
            </div>
          )}
          <div className="bx-edit-actions">
            <Button disabled={saving} onClick={close}>
              {t('common.cancel')}
            </Button>
            <Button
              type="primary"
              status={disable ? 'danger' : undefined}
              loading={saving}
              disabled={!ready}
              onClick={save}
            >
              {t(disable ? 'auditDelivery.confirmStop' : 'auditDelivery.save')}
            </Button>
          </div>
        </>
      }
    >
      {problem ? (
        <div className="bx-stack">
          <Alert type="warning" content={t(`auditDelivery.${problem}`)} />
          <Button
            onClick={() => {
              setProblem(undefined)
              setReload((v) => v + 1)
            }}
          >
            {t('auditDelivery.reload')}
          </Button>
        </div>
      ) : !status ? (
        <span role="status">{t('common.loading')}</span>
      ) : (
        <div className="bx-audit-delivery">
          <DeliveryStatus status={status} />
          {canClear && (
            <FilterTabs
              wrap
              value={disable ? 'stop' : 'replace'}
              disabled={saving}
              label={t('auditDelivery.choose')}
              options={[
                { value: 'replace', label: t('auditDelivery.replace') },
                { value: 'stop', label: t('auditDelivery.stop') },
              ]}
              onChange={(value) => switchMode(value === 'stop')}
            />
          )}
          {disable ? (
            <Alert type="warning" content={t('auditDelivery.clear')} />
          ) : (
            <>
              <div className="bx-audit-delivery-field">
                <label htmlFor="audit-endpoint">{t('auditDelivery.endpoint')}</label>
                <Input
                  id="audit-endpoint"
                  value={address}
                  autoComplete="off"
                  spellCheck={false}
                  inputMode="url"
                  placeholder="https://"
                  disabled={saving}
                  status={url && !valid ? 'error' : undefined}
                  onChange={(v) => {
                    setAddress(v)
                    resetConfirmation()
                  }}
                />
                <span className="bx-muted">{t('auditDelivery.hint')}</span>
                {url && !valid && (
                  <span role="alert" className="bx-form-error">
                    {t('auditDelivery.invalid')}
                  </span>
                )}
                {valid && /^http:/i.test(url) && (
                  <Alert type="warning" content={t('auditDelivery.insecure')} />
                )}
              </div>
              <div className="bx-audit-delivery-field">
                <Checkbox
                  disabled={saving}
                  checked={signed}
                  onChange={(value) => {
                    setSigned(value)
                    setSecret('')
                    resetConfirmation()
                  }}
                >
                  {t('auditDelivery.sign')}
                </Checkbox>
                {signed ? (
                  <Input.Password
                    aria-label={t('auditDelivery.secret')}
                    autoComplete="new-password"
                    disabled={saving}
                    value={secret}
                    placeholder={t('auditDelivery.secretHint')}
                    onChange={(v) => {
                      setSecret(v)
                      resetConfirmation()
                    }}
                  />
                ) : (
                  <Alert type="warning" content={t('auditDelivery.missing')} />
                )}
              </div>
              <div className="bx-muted">{t('auditDelivery.scope')}</div>
            </>
          )}
          <Checkbox disabled={saving} checked={confirmed} onChange={setConfirmed}>
            {t(disable ? 'auditDelivery.confirmClear' : 'auditDelivery.agree')}
          </Checkbox>
        </div>
      )}
    </Drawer>
  )
}

function DeliveryStatus({ status }: { status: AuditWebhookStatus }) {
  const { t } = useTranslation()
  if (status.unavailable) return <Alert type="error" content={t('auditDelivery.unavailable')} />
  return (
    <div className="bx-audit-delivery-field">
      <div className="bx-actions">
        <span>{t('auditDelivery.status')}</span>
        <Tag color={status.enabled ? 'green' : undefined}>
          {t(status.enabled ? 'auditDelivery.active' : 'auditDelivery.disabled')}
        </Tag>
        {status.enabled && (
          <Tag color={status.signed ? 'arcoblue' : 'orange'}>
            {t(status.signed ? 'auditDelivery.signature' : 'auditDelivery.unsigned')}
          </Tag>
        )}
        {status.encrypted && <Tag>{t('auditDelivery.protected')}</Tag>}
      </div>
      {status.updatedAt && (
        <span className="bx-muted">
          {t('auditDelivery.updated', { time: formatUtcTime(status.updatedAt) })}
        </span>
      )}
      {status.enabled && !status.encrypted && (
        <Alert type="warning" content={t('auditDelivery.legacy')} />
      )}
    </div>
  )
}

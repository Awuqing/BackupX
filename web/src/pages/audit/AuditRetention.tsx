import { Alert, Button, Checkbox, Input, Message, Modal } from '@arco-design/web-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { IconSettings } from '../../components/icons'
import { fetchSettings, updateSettings } from '../../services/system'
import { useAuthStore } from '../../stores/auth'
import { resolveErrorMessage } from '../../utils/error'
import { isAdmin } from '../../utils/permissions'

export function AuditRetention() {
  const { t } = useTranslation()
  const admin = isAdmin(useAuthStore((state) => state.user))
  const [open, setOpen] = useState(false)
  if (!admin) return null
  return (
    <>
      <Button
        aria-label={t('retention.title')}
        icon={<IconSettings />}
        onClick={() => setOpen(true)}
      >
        <span className="bx-audit-wide">{t('retention.title')}</span>
        <span className="bx-audit-short bx-audit-after-icon">{t('retention.action')}</span>
      </Button>
      {open && <PolicyDialog close={() => setOpen(false)} />}
    </>
  )
}

function PolicyDialog({ close }: { close: () => void }) {
  const { t } = useTranslation()
  const [version, setVersion] = useState(0)
  const [current, setCurrent] = useState<number>()
  const [draft, setDraft] = useState('')
  const [confirmed, setConfirmed] = useState(false)
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  useEffect(() => {
    const controller = new AbortController()
    setError('')
    void fetchSettings(controller.signal)
      .then((settings) => {
        if (controller.signal.aborted) return
        const raw = settings.audit_retention_days?.trim() ?? '0'
        if (!/^\d+$/.test(raw) || !Number.isSafeInteger(Number(raw)))
          throw new Error(t('retention.invalidCurrent'))
        setCurrent(Number(raw))
        setDraft(raw)
      })
      .catch((reason) => {
        if (!controller.signal.aborted) setError(resolveErrorMessage(reason, t('retention.failed')))
      })
    return () => controller.abort()
  }, [version, t])

  const days = Number(draft)
  const valid = /^\d+$/.test(draft) && days <= 3650
  const shortening = valid && current !== undefined && days > 0 && (current === 0 || days < current)
  const disabled =
    saving || current === undefined || days === current || !valid || (shortening && !confirmed)

  async function save() {
    if (disabled) return
    setSaving(true)
    try {
      await updateSettings({ audit_retention_days: String(days) })
      Message.success(t('retention.saved'))
      close()
    } catch (reason) {
      setSaving(false)
      Message.error(resolveErrorMessage(reason, t('retention.saveFailed')))
    }
  }
  return (
    <Modal
      visible
      title={t('retention.title')}
      style={{ width: 'min(460px, calc(100vw - 24px))' }}
      confirmLoading={saving}
      okText={t('common.save')}
      cancelText={t('common.cancel')}
      okButtonProps={{ disabled, status: shortening ? 'danger' : undefined }}
      cancelButtonProps={{ disabled: saving }}
      maskClosable={false}
      closable={!saving}
      escToExit={!saving}
      onCancel={close}
      onOk={save}
    >
      {error ? (
        <Alert
          type="error"
          content={error}
          action={<Button onClick={() => setVersion((v) => v + 1)}>{t('common.retry')}</Button>}
        />
      ) : current === undefined ? (
        <span role="status">{t('common.loading')}</span>
      ) : (
        <div className="bx-stack" style={{ gap: 12 }}>
          <span>
            {current === 0 ? t('retention.forever') : t('retention.current', { count: current })}
          </span>
          <Input
            inputMode="numeric"
            aria-label={t('retention.label')}
            value={draft}
            disabled={saving}
            suffix={t('retention.unit')}
            status={valid ? undefined : 'error'}
            onChange={(value) => {
              setDraft(value)
              setConfirmed(false)
            }}
          />
          <span className="bx-muted">{t('retention.help')}</span>
          {shortening && (
            <>
              <Alert type="warning" content={t('retention.warning', { count: days })} />
              <Checkbox checked={confirmed} onChange={setConfirmed} disabled={saving}>
                {t('retention.acknowledge')}
              </Checkbox>
            </>
          )}
        </div>
      )}
    </Modal>
  )
}

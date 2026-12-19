import { Alert, Button, Input, InputNumber, Message, Modal, Select } from '@arco-design/web-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { AdminRoleSelect } from '../../components/admin/AdminRoleSelect'
import { IconCopy } from '../../components/icons'
import { createApiKey, type ApiKeyCreateResult } from '../../services/api-keys'
import type { UserRole } from '../../services/users'
import { resolveErrorMessage } from '../../utils/error'
import { formatUtcTime } from '../../utils/format'

export function ApiKeyDialog({ close, created }: { close: () => void; created: () => void }) {
  const { t } = useTranslation()
  const [name, setName] = useState('')
  const [role, setRole] = useState<UserRole>('viewer')
  const [period, setPeriod] = useState(720)
  const [custom, setCustom] = useState<number>()
  const [working, setWorking] = useState(false)
  const [error, setError] = useState('')
  const [result, setResult] = useState<ApiKeyCreateResult>()
  const [revealed, setRevealed] = useState(false)

  async function save() {
    if (working || result) return
    if (!name.trim()) return setError(t('access.keyRequired'))
    const ttlHours = period < 0 ? custom : period
    if (
      ttlHours === undefined ||
      !Number.isInteger(ttlHours) ||
      ttlHours < (period < 0 ? 1 : 0) ||
      ttlHours > 87600
    )
      return setError(t('access.invalidTtl'))
    setWorking(true)
    setError('')
    try {
      const key = await createApiKey({ name: name.trim(), role, ttlHours })
      setResult(key)
      created()
    } catch (reason) {
      setError(resolveErrorMessage(reason, t('access.issueFailed')))
    } finally {
      setWorking(false)
    }
  }
  async function copy() {
    if (!result) return
    try {
      await navigator.clipboard.writeText(result.plainKey)
      Message.success(t('access.copied'))
    } catch {
      setRevealed(true)
      Message.info(t('access.copyManual'))
    }
  }
  return (
    <Modal
      visible
      title={t(result ? 'access.saveKey' : 'access.issue')}
      style={{ width: 'min(500px, calc(100vw - 24px))' }}
      maskClosable={false}
      escToExit={!result && !working}
      closable={!result && !working}
      onCancel={close}
      footer={
        <div className="bx-edit-actions">
          {result ? (
            <Button type="primary" onClick={close}>
              {t('access.savedKey')}
            </Button>
          ) : (
            <>
              <Button disabled={working} onClick={close}>
                {t('common.cancel')}
              </Button>
              <Button type="primary" loading={working} onClick={save}>
                {t('access.generate')}
              </Button>
            </>
          )}
        </div>
      }
    >
      {result ? (
        <div className="admin-key-result">
          <Alert type="warning" content={t('access.once')} />
          <div className="bx-stack">
            <span>{result.apiKey.name}</span>
            <span className="bx-muted">
              {result.apiKey.expiresAt
                ? t('access.endsAt', { time: formatUtcTime(result.apiKey.expiresAt) })
                : t('access.unlimited')}
            </span>
          </div>
          {revealed ? (
            <Input.TextArea
              aria-label={t('access.keyValue')}
              value={result.plainKey}
              readOnly
              autoSize={{ minRows: 2, maxRows: 4 }}
            />
          ) : (
            <span>{result.apiKey.prefix}…</span>
          )}
          <div className="bx-actions">
            <Button icon={<IconCopy />} type="outline" onClick={copy}>
              {t('access.copy')}
            </Button>
            <Button type="text" onClick={() => setRevealed((value) => !value)}>
              {t(revealed ? 'access.hideKey' : 'access.revealKey')}
            </Button>
          </div>
        </div>
      ) : (
        <div className="bx-admin-form">
          <div className="bx-admin-wide">
            <div>{t('common.name')} *</div>
            <Input
              aria-label={t('common.name')}
              autoComplete="off"
              maxLength={128}
              showWordLimit
              placeholder="backup-monitor"
              value={name}
              onChange={setName}
            />
          </div>
          <div>
            <div>{t('access.role')}</div>
            <AdminRoleSelect value={role} onChange={setRole} />
          </div>
          <div>
            <div>{t('access.lifetime')}</div>
            <Select
              aria-label={t('access.lifetime')}
              value={period}
              onChange={setPeriod}
              options={[
                ...[1, 7, 30, 90, 365].map((count) => ({
                  value: count * 24,
                  label: t('access.days', { count }),
                })),
                { value: -1, label: t('access.custom') },
                { value: 0, label: t('access.unlimited') },
              ]}
            />
          </div>
          {period < 0 && (
            <div className="bx-admin-wide">
              <div>{t('access.hours')}</div>
              <InputNumber
                aria-label={t('access.hours')}
                value={custom}
                onChange={setCustom}
                min={1}
                max={87600}
                style={{ width: '100%' }}
              />
            </div>
          )}
          <div className="bx-admin-wide bx-muted">{t('access.role_' + role)}</div>
          {period === 0 && (
            <div className="bx-admin-wide">
              <Alert type="warning" content={t('access.unlimitedHint')} />
            </div>
          )}
          {error && (
            <div className="bx-admin-wide bx-form-error" role="alert">
              {error}
            </div>
          )}
        </div>
      )}
    </Modal>
  )
}

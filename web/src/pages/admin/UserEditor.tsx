import { Button, Drawer, Input, Switch } from '@arco-design/web-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { AdminRoleSelect } from '../../components/admin/AdminRoleSelect'
import type { UserSummary, UserUpsertPayload } from '../../services/users'
import { resolveErrorMessage } from '../../utils/error'
import { accountError, newPasswordError } from '../../components/account/validation'

interface Props {
  user: UserSummary | null
  self: boolean
  protectedAdmin: boolean
  submit: (value: UserUpsertPayload) => Promise<void>
  close: () => void
}

export function UserEditor({ user, self, protectedAdmin, submit, close }: Props) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState<UserUpsertPayload>({
    username: user?.username ?? '',
    displayName: user?.displayName ?? '',
    password: '',
    email: user?.email ?? '',
    phone: user?.phone ?? '',
    role: user?.role ?? 'operator',
    disabled: user?.disabled ?? false,
  })
  const [working, setWorking] = useState(false)
  const [error, setError] = useState('')
  const guard = self || protectedAdmin
  const factorsChanged = Boolean(
    user &&
    ((user.emailOtpEnabled && user.email !== draft.email?.trim()) ||
      (user.smsOtpEnabled && user.phone !== draft.phone?.trim())),
  )
  const endsSession =
    user && (draft.password || draft.role !== user.role || draft.disabled !== user.disabled)
  function change(patch: Partial<UserUpsertPayload>) {
    setDraft((current) => ({ ...current, ...patch }))
    setError('')
  }
  async function save() {
    if (working) return
    const payload = {
      ...draft,
      username: draft.username.trim(),
      displayName: draft.displayName.trim(),
      email: draft.email?.trim(),
      phone: draft.phone?.trim(),
    }
    const password = payload.password ?? ''
    const problem =
      accountError(payload.username, payload.displayName) ||
      ((!user || password) && newPasswordError(password))
    if (problem) return setError(t(problem))
    setWorking(true)
    try {
      await submit(payload)
      close()
    } catch (reason) {
      setError(resolveErrorMessage(reason, t('access.saveFailed')))
    } finally {
      setWorking(false)
    }
  }
  const passwordLabel = t(user ? 'access.newPassword' : 'access.firstPassword')
  return (
    <Drawer
      visible
      width="min(560px,100vw)"
      className="bx-edit-drawer"
      title={t(user ? 'access.editUser' : 'access.createUser')}
      closable={!working}
      escToExit={!working}
      maskClosable={false}
      onCancel={close}
      footer={
        <>
          {error && (
            <div className="bx-form-error" role="alert">
              {error}
            </div>
          )}
          <div className="bx-edit-actions">
            <Button disabled={working} onClick={close}>
              {t('common.cancel')}
            </Button>
            <Button type="primary" loading={working} onClick={save}>
              {t('common.save')}
            </Button>
          </div>
        </>
      }
    >
      <div className="bx-admin-form">
        <div>
          <div>{t('auth.username')} *</div>
          <Input
            aria-label={t('auth.username')}
            disabled={!!user || working}
            value={draft.username}
            autoComplete="off"
            placeholder={t('access.nameHint')}
            onChange={(username) => change({ username })}
          />
        </div>
        <div>
          <div>{t('access.display')} *</div>
          <Input
            aria-label={t('access.display')}
            disabled={working}
            value={draft.displayName}
            onChange={(displayName) => change({ displayName })}
          />
        </div>
        <div>
          <div>{t('access.email')}</div>
          <Input
            aria-label={t('access.email')}
            disabled={working}
            value={draft.email}
            maxLength={255}
            onChange={(email) => change({ email })}
          />
        </div>
        <div>
          <div>{t('access.phone')}</div>
          <Input
            aria-label={t('access.phone')}
            disabled={working}
            value={draft.phone}
            maxLength={64}
            onChange={(phone) => change({ phone })}
          />
        </div>
        {factorsChanged && (
          <div className="bx-admin-wide bx-muted" role="status">
            {t('access.contactHint')}
          </div>
        )}
        <div className="bx-admin-wide">
          <div>
            {passwordLabel}
            {!user && ' *'}
          </div>
          <Input.Password
            aria-label={passwordLabel}
            disabled={working}
            autoComplete="new-password"
            value={draft.password}
            placeholder={t('access.passwordHint')}
            onChange={(password) => change({ password })}
          />
        </div>
        <div>
          <div>{t('access.role')} *</div>
          <AdminRoleSelect
            disabled={guard || working}
            value={draft.role}
            onChange={(role) => change({ role })}
          />
        </div>
        <div>
          <div>{t('access.accountState')}</div>
          <div className="admin-switch-field">
            <Switch
              aria-label={t('access.accountState')}
              disabled={guard || working}
              checked={!draft.disabled}
              onChange={(value) => change({ disabled: !value })}
            />
            <span>{t(draft.disabled ? 'access.disabled' : 'access.enabled')}</span>
          </div>
        </div>
        <div className="bx-admin-wide bx-muted">
          {t(self ? 'access.self' : protectedAdmin ? 'access.last' : 'access.role_' + draft.role)}
        </div>
        {endsSession && (
          <div className="bx-admin-wide bx-muted" role="status">
            {t('access.endHint')}
          </div>
        )}
      </div>
    </Drawer>
  )
}

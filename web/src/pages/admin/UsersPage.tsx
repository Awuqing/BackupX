import { Alert, Button, Message } from '@arco-design/web-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'
import { AdminDataSection } from '../../components/admin/AdminDataSection'
import { IconPlus, IconRefresh } from '../../components/icons'
import { useLiveQuery } from '../../hooks/useLiveQuery'
import {
  createUser,
  deleteUser,
  listUsers,
  resetUserTwoFactor,
  revokeUserSessions,
  updateUser,
  type UserSummary,
  type UserUpsertPayload,
} from '../../services/users'
import { useAuthStore } from '../../stores/auth'
import { RecordPagination } from '../backup-records/RecordControls'
import { AccessConfirmation } from './AccessConfirmation'
import { AccessFilters } from './AccessFilters'
import { useAccessFilters } from './useAccessFilters'
import { UserEditor } from './UserEditor'
import { UserTable, type UserAction } from './UserTable'

const events = new Set<string>()
const load = (_: null, signal: AbortSignal) => listUsers(signal)
const views = {
  enabled: (item: UserSummary) => !item.disabled,
  disabled: (item: UserSummary) => item.disabled,
  mfa: (item: UserSummary) => !item.disabled && item.mfaEnabled,
  missingMfa: (item: UserSummary) => !item.disabled && !item.mfaEnabled,
}

export function UsersPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const current = useAuthStore((state) => state.user)
  const { loading, error, result, refresh } = useLiveQuery(
    null,
    load,
    events,
    t('access.loadUsers'),
  )
  const items = result ?? []
  const { filter, select, isSelected, pageItems, pagination } = useAccessFilters(items, {
    idField: 'userId',
    values: (item) => [item.username, item.displayName, item.email, item.phone],
    views,
  })
  const enabled = items.filter(views.enabled).length
  const admins = items.filter((item) => item.role === 'admin' && !item.disabled).length
  const configured = items.filter(views.mfa).length
  const [editor, setEditor] = useState<UserSummary | null>()
  const [pending, setPending] = useState<{ type: UserAction; item: UserSummary }>()
  const last = (item: UserSummary) => item.role === 'admin' && !item.disabled && admins <= 1

  async function save(payload: UserUpsertPayload) {
    const { token } = useAuthStore.getState()
    const updated = editor ? await updateUser(editor.id, payload) : await createUser(payload)
    const auth = useAuthStore.getState()
    if (auth.token !== token) return
    if (updated.id === current?.id) {
      if (payload.password) {
        Message.success(t('auth.passwordRenewed'))
        auth.logout()
        return
      }
      auth.setUser(updated)
    }
    Message.success(t(editor ? 'access.updated' : 'access.created'))
    refresh()
  }

  async function perform() {
    if (!pending) return
    const { item, type } = pending
    const { token } = useAuthStore.getState()
    if (type === 'removeUser') await deleteUser(item.id)
    else if (type === 'sessions') await revokeUserSessions(item.id)
    else await resetUserTwoFactor(item.id)
    const auth = useAuthStore.getState()
    if (auth.token !== token) return
    if (current?.id === item.id) {
      Message.success(t(type === 'sessions' ? 'access.signedOut' : 'auth.mfaRenewed'))
      auth.logout()
      return
    }
    Message.success(t('access.' + type + 'Done'))
    refresh()
  }

  return (
    <AdminDataSection
      title={t('access.accounts')}
      actions={
        <div className="bx-actions">
          <Button loading={loading} icon={<IconRefresh />} onClick={refresh}>
            {t('common.refresh')}
          </Button>
          <Button onClick={() => navigate('/audit?category=user')}>{t('access.userAudit')}</Button>
          <Button type="primary" icon={<IconPlus />} onClick={() => setEditor(null)}>
            {t('access.createUser')}
          </Button>
        </div>
      }
      metrics={[
        {
          label: t('access.totalUsers'),
          value: result ? items.length : '—',
          detail: t('access.allRoles'),
          select: () => select(),
          active: !filter.active,
        },
        {
          label: t('access.enabledUsers'),
          value: result ? enabled : '—',
          detail: result ? t('access.disabledCount', { count: items.length - enabled }) : '—',
          select: () => select('enabled'),
          active: isSelected('enabled'),
        },
        {
          label: t('menu.administrator'),
          value: result ? admins : '—',
          detail: t('access.enabledAdmins'),
          select: () => select('enabled', 'admin'),
          active: isSelected('enabled', 'admin'),
        },
        {
          label: t('access.unprotected'),
          value: result ? enabled - configured : '—',
          detail: result ? t('access.coverage', { count: configured, total: enabled }) : '—',
          select: () => select('missingMfa'),
          active: isSelected('missingMfa'),
        },
      ]}
      toolbar={<AccessFilters label={t('access.searchUsers')} filter={filter} />}
    >
      {error ? (
        <Alert
          type="error"
          content={error}
          action={<Button onClick={refresh}>{t('common.retry')}</Button>}
        />
      ) : (
        <>
          <UserTable
            items={pageItems}
            currentId={current?.id}
            loading={loading && !result}
            last={last}
            edit={setEditor}
            action={(type, item) => setPending({ type, item })}
          />
          <RecordPagination {...pagination} />
        </>
      )}
      {editor !== undefined && (
        <UserEditor
          user={editor}
          self={!!editor && editor.id === current?.id}
          protectedAdmin={!!editor && last(editor)}
          submit={save}
          close={() => setEditor(undefined)}
        />
      )}
      {pending && (
        <AccessConfirmation
          action={t('access.' + pending.type)}
          subject={pending.item.username + ' · #' + pending.item.id}
          danger
          detail={t(
            pending.type === 'resetMfa'
              ? 'auth.mfaResetHint'
              : pending.type === 'sessions'
                ? 'access.sessionsHint'
                : 'access.removeUserHint',
          )}
          perform={perform}
          close={() => setPending(undefined)}
        />
      )}
    </AdminDataSection>
  )
}

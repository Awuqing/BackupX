import { Button, Empty, Table, Tag, Tooltip } from '@arco-design/web-react'
import type { ColumnProps } from '@arco-design/web-react/es/Table'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import type { UserSummary } from '../../services/users'
import { formatUtcTime } from '../../utils/format'

export type UserAction = 'sessions' | 'resetMfa' | 'removeUser'
type Props = {
  items: UserSummary[]
  loading: boolean
  currentId?: number
  last: (item: UserSummary) => boolean
  edit: (item: UserSummary) => void
  action: (type: UserAction, item: UserSummary) => void
}

function Factors({ user }: { user: UserSummary }) {
  const { t } = useTranslation()
  return (
    <div className="bx-stack">
      <span className="bx-mobile-label">{t('menu.security')}</span>
      {user.mfaEnabled ? (
        <div className="bx-actions">
          {user.twoFactorEnabled && (
            <Tag size="small" color="green">
              TOTP
            </Tag>
          )}
          {user.webAuthnEnabled && (
            <Tag size="small" color="arcoblue">
              Passkey {user.webAuthnCredentialCount}
            </Tag>
          )}
          {user.emailOtpEnabled && <Tag size="small">{t('access.email')}</Tag>}
          {user.smsOtpEnabled && <Tag size="small">{t('access.sms')}</Tag>}
        </div>
      ) : (
        <span className="bx-muted">{t('access.unconfigured')}</span>
      )}
      {user.trustedDeviceCount > 0 && (
        <span className="bx-muted">{t('access.devices', { count: user.trustedDeviceCount })}</span>
      )}
      {user.twoFactorEnabled && (
        <span className="bx-muted">
          {t('access.codes', { count: user.twoFactorRecoveryCodesRemaining })}
        </span>
      )}
    </div>
  )
}

export function UserTable({ items, loading, currentId, last, edit, action }: Props) {
  const { t } = useTranslation()
  const columns: ColumnProps<UserSummary>[] = [
    {
      title: t('access.identity'),
      className: 'bx-row-main',
      dataIndex: 'username',
      width: '30%',
      render: (_, item) => (
        <div className="bx-stack">
          <div className="bx-actions">
            <span>{item.username}</span>
            {item.id === currentId && (
              <Tag size="small" color="arcoblue">
                {t('access.current')}
              </Tag>
            )}
            <Tag size="small" color={item.disabled ? 'gray' : 'green'}>
              {t(item.disabled ? 'access.disabled' : 'access.enabled')}
            </Tag>
          </div>
          <span className="bx-muted">
            {item.displayName} ·{' '}
            {t(item.role === 'admin' ? 'menu.administrator' : 'menu.' + item.role)} · #{item.id}
          </span>
          <time dateTime={item.createdAt} className="bx-muted">
            {formatUtcTime(item.createdAt)} UTC
          </time>
        </div>
      ),
    },
    {
      title: t('access.contact'),
      dataIndex: 'email',
      render: (_, item) => (
        <div className="bx-stack">
          <span className="bx-mobile-label">{t('access.contact')}</span>
          <span>{item.email || '—'}</span>
          <span className="bx-muted">{item.phone || '—'}</span>
        </div>
      ),
    },
    {
      title: t('menu.security'),
      dataIndex: 'mfaEnabled',
      width: '20%',
      render: (_, item) => <Factors user={item} />,
    },
    {
      title: t('common.actions'),
      dataIndex: 'id',
      className: 'bx-row-actions',
      width: 222,
      render: (_, item) => {
        const protectedRow = item.id === currentId || last(item)
        const remove = (
          <Button
            type="text"
            size="small"
            status="danger"
            disabled={protectedRow}
            onClick={() => action('removeUser', item)}
          >
            {t('common.delete')}
          </Button>
        )
        return (
          <div className="bx-admin-actions">
            <Button type="text" size="small" onClick={() => edit(item)}>
              {t('common.edit')}
            </Button>
            <Link className="bx-link" to={'/audit?targetType=user&targetId=' + item.id}>
              {t('access.history')}
            </Link>
            <Button
              type="text"
              size="small"
              disabled={item.disabled}
              onClick={() => action('sessions', item)}
            >
              {t('access.sessions')}
            </Button>
            {item.mfaEnabled && (
              <Button type="text" size="small" onClick={() => action('resetMfa', item)}>
                {t('access.resetMfa')}
              </Button>
            )}
            {protectedRow ? (
              <Tooltip content={t(item.id === currentId ? 'access.noSelfDelete' : 'access.last')}>
                <span>{remove}</span>
              </Tooltip>
            ) : (
              remove
            )}
          </div>
        )
      },
    },
  ]
  return (
    <Table
      className="bx-data-table"
      loading={loading}
      rowKey="id"
      columns={columns}
      data={items}
      pagination={false}
      border={false}
      noDataElement={<Empty description={t('access.noUsers')} />}
    />
  )
}

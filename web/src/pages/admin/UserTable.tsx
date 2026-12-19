import { Button, Dropdown, Empty, Menu, Table, Tag } from '@arco-design/web-react'
import type { ColumnProps } from '@arco-design/web-react/es/Table'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { IconMore } from '../../components/icons'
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
      width: 185,
      render: (_, item) => {
        const protectedRow = item.id === currentId || last(item)
        return (
          <div className="bx-admin-actions">
            <Button type="text" size="small" onClick={() => edit(item)}>
              {t('common.edit')}
            </Button>
            <Link className="bx-link" to={'/audit?targetType=user&targetId=' + item.id}>
              {t('access.history')}
            </Link>
            <Dropdown
              trigger="click"
              position="br"
              droplist={
                <Menu>
                  <Menu.Item
                    key="sessions"
                    disabled={item.disabled}
                    onClick={() => action('sessions', item)}
                  >
                    {t('access.sessions')}
                  </Menu.Item>
                  {item.mfaEnabled && (
                    <Menu.Item key="mfa" onClick={() => action('resetMfa', item)}>
                      {t('access.resetMfa')}
                    </Menu.Item>
                  )}
                  <Menu.Item
                    key="delete"
                    disabled={protectedRow}
                    onClick={() => action('removeUser', item)}
                  >
                    {protectedRow
                      ? t(item.id === currentId ? 'access.noSelfDelete' : 'access.last')
                      : t('access.removeUser')}
                  </Menu.Item>
                </Menu>
              }
            >
              <Button
                size="small"
                icon={<IconMore />}
                aria-label={t('access.more', { name: item.username })}
              />
            </Dropdown>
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

import { Button, Empty, Table, Tag } from '@arco-design/web-react'
import type { ColumnProps } from '@arco-design/web-react/es/Table'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import type { ApiKeySummary } from '../../services/api-keys'
import { formatUtcTime } from '../../utils/format'
import { keyViews, resolveApiKeyStatus } from './key-lifecycle'

export type KeyAction = 'enable' | 'disable' | 'revoke'

interface Props {
  items: ApiKeySummary[]
  now: number
  loading: boolean
  action: (type: KeyAction, item: ApiKeySummary) => void
}

export function ApiKeyTable({ items, loading, now, action }: Props) {
  const { t } = useTranslation()
  const views = keyViews(now)
  const columns: ColumnProps<ApiKeySummary>[] = [
    {
      title: t('access.keyAndRole'),
      dataIndex: 'name',
      className: 'bx-row-main',
      width: '32%',
      render: (_, item) => {
        const status = resolveApiKeyStatus(item, now)
        return (
          <div className="bx-stack">
            <div className="bx-actions">
              <span>{item.name}</span>
              <Tag
                size="small"
                color={status === 'expired' ? 'orange' : item.disabled ? 'gray' : 'green'}
              >
                {t('access.' + status)}
              </Tag>
            </div>
            <span className="bx-muted">
              {item.prefix}… ·{' '}
              {t(item.role === 'admin' ? 'menu.administrator' : 'menu.' + item.role)} · #{item.id}
            </span>
            <span className="bx-muted">
              {item.createdBy || '—'} ·{' '}
              <time dateTime={item.createdAt}>{formatUtcTime(item.createdAt)} UTC</time>
            </span>
          </div>
        )
      },
    },
    {
      title: t('access.lastUsed') + ' (UTC)',
      dataIndex: 'lastUsedAt',
      render: (_, item) => (
        <div className="bx-stack">
          <span className="bx-mobile-label">{t('access.lastUsed')} (UTC)</span>
          {item.lastUsedAt ? (
            <time dateTime={item.lastUsedAt}>{formatUtcTime(item.lastUsedAt)}</time>
          ) : (
            <span className="bx-muted">{t('access.unused')}</span>
          )}
        </div>
      ),
    },
    {
      title: t('access.expires') + ' (UTC)',
      dataIndex: 'expiresAt',
      render: (_, item) => (
        <div className="bx-stack">
          <span className="bx-mobile-label">{t('access.expires')} (UTC)</span>
          {item.expiresAt ? (
            <time dateTime={item.expiresAt}>{formatUtcTime(item.expiresAt)}</time>
          ) : (
            <span className="bx-muted">{t('access.unlimited')}</span>
          )}
          {views.expiring(item) && (
            <Tag color="orange" size="small">
              {t('access.expiring')}
            </Tag>
          )}
        </div>
      ),
    },
    {
      title: t('common.actions'),
      dataIndex: 'id',
      className: 'bx-row-actions',
      width: 220,
      render: (_, item) => (
        <div className="bx-admin-actions">
          <Link className="bx-link" to={'/audit?targetType=api_key&targetId=' + item.id}>
            {t('access.history')}
          </Link>
          {!views.expired(item) && (
            <Button
              type="text"
              size="small"
              onClick={() => action(item.disabled ? 'enable' : 'disable', item)}
            >
              {t(item.disabled ? 'access.enable' : 'access.disable')}
            </Button>
          )}
          <Button type="text" size="small" status="danger" onClick={() => action('revoke', item)}>
            {t('access.revoke')}
          </Button>
        </div>
      ),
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
      noDataElement={<Empty description={t('access.noKeys')} />}
    />
  )
}

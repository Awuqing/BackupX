import { Button, Empty, Table, Tag } from '@arco-design/web-react'
import type { ColumnProps } from '@arco-design/web-react/es/Table'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { getNotificationTypeLabel } from '../../components/notifications/field-config'
import { channelEvents, subscriptions } from '../../components/notifications/subscriptions'
import type { NotificationSummary } from '../../types/notifications'
import { formatUtcTime } from '../../utils/format'

type Props = {
  items: NotificationSummary[]
  loading: boolean
  editing?: number
  write: boolean
  edit: (id: number) => void
  confirm: (action: 'test' | 'delete', item: NotificationSummary) => void
}

export function ChannelTable({ items, loading, editing, write, edit, confirm }: Props) {
  const { t } = useTranslation()
  const columns: ColumnProps<NotificationSummary>[] = [
    {
      title: t('notification.channel'),
      dataIndex: 'name',
      className: 'bx-row-main',
      width: '24%',
      render: (_, item) => (
        <div className="bx-stack">
          <div className="bx-actions">
            {write && !item.loginOtp ? (
              <button
                className="bx-link"
                type="button"
                disabled={!!editing}
                onClick={() => edit(item.id)}
              >
                {item.name}
              </button>
            ) : (
              <span>{item.name}</span>
            )}
            <Tag size="small" color={item.enabled ? 'green' : 'gray'}>
              {t(item.enabled ? 'common.enabled' : 'common.disabled')}
            </Tag>
            {item.loginOtp && (
              <Tag size="small" color="blue">
                {t(item.type === 'email' ? 'loginDelivery.email' : 'loginDelivery.sms')}
              </Tag>
            )}
          </div>
          <span className="bx-muted">
            {getNotificationTypeLabel(item.type)} · #{item.id}
          </span>
        </div>
      ),
    },
    {
      title: t('notification.subscribed'),
      dataIndex: 'eventTypes',
      className: 'bx-row-main',
      render: (_, item) => {
        const events = subscriptions(item)
        return (
          <div className="bx-actions">
            {events.length ? (
              events.map((event) => (
                <Tag key={event} size="small">
                  {channelEvents.includes(event) ? t('events.' + event) : event}
                </Tag>
              ))
            ) : (
              <span className="bx-muted">{t('notification.emptyEvents')}</span>
            )}
          </div>
        )
      },
    },
    {
      title: t('common.updatedAt') + ' (UTC)',
      dataIndex: 'updatedAt',
      width: 174,
      render: (_, item) => (
        <div className="bx-stack">
          <span className="bx-mobile-label">{t('common.updatedAt')} (UTC)</span>
          <time dateTime={item.updatedAt}>{formatUtcTime(item.updatedAt)}</time>
          <Link className="bx-link" to={'/audit?targetType=notification&targetId=' + item.id}>
            {t('notification.history')}
          </Link>
        </div>
      ),
    },
  ]
  if (write)
    columns.push({
      title: t('common.actions'),
      dataIndex: 'id',
      width: 230,
      className: 'bx-row-actions',
      render: (_, item) => (
        <div className="bx-channel-buttons">
          {!item.loginOtp && (
            <Button
              type="text"
              size="small"
              loading={editing === item.id}
              disabled={!!editing}
              onClick={() => edit(item.id)}
            >
              {t('common.edit')}
            </Button>
          )}
          <Button
            type="text"
            size="small"
            disabled={!!editing}
            onClick={() => confirm('test', item)}
          >
            {t('notification.test')}
          </Button>
          {!item.loginOtp && (
            <Button
              type="text"
              size="small"
              status="danger"
              disabled={!!editing}
              onClick={() => confirm('delete', item)}
            >
              {t('common.delete')}
            </Button>
          )}
          {item.loginOtp && <span className="bx-muted">{t('loginDelivery.locked')}</span>}
        </div>
      ),
    })
  return (
    <Table
      className="bx-data-table"
      columns={columns}
      rowKey="id"
      data={items}
      loading={loading}
      pagination={false}
      border={false}
      noDataElement={<Empty description={t('notification.empty')} />}
    />
  )
}

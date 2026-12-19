import { Badge, Button, Drawer, Empty, Notification, Tag } from '@arco-design/web-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { IconNotification } from '../icons'
import { useEventStream, type SystemEvent } from '../../hooks/useEventStream'
import { useEventStore } from '../../stores/events'
import { formatDateTime } from '../../utils/format'
import { FilterTabs } from './FilterTabs'
import './event-center.css'

const severity = new Map<string, 'success' | 'error' | 'warning'>([
  ['backup_success', 'success'],
  ['backup_failed', 'error'],
  ['restore_success', 'success'],
  ['restore_failed', 'error'],
  ['verify_success', 'success'],
  ['verify_failed', 'error'],
  ['sla_violation', 'warning'],
  ['storage_unhealthy', 'error'],
  ['storage_capacity_warning', 'warning'],
  ['replication_success', 'success'],
  ['replication_failed', 'error'],
  ['agent_outdated', 'warning'],
])
const colors = { success: 'green', error: 'red', warning: 'orange' }
const destinations = [
  ['restoreId', '/restore/records', 'restoreRecords'],
  ['verifyId', '/verify/records', 'verification'],
  ['replicationId', '/replication/records', 'replication'],
  ['recordId', '/backup/records', 'backupRecords'],
  ['backupRecordId', '/backup/records', 'backupRecords'],
  ['storageTargetId', '/storage-targets', 'storageTargets'],
  ['taskId', '/backup/tasks', 'backupTasks'],
  ['nodeId', '/nodes', 'nodes'],
] as const

function eventTarget(event: SystemEvent) {
  for (const [key, path, label] of destinations) {
    const id = event.fields?.[key]
    if (typeof id !== 'number' || !Number.isSafeInteger(id) || id <= 0) continue
    const param = key === 'backupRecordId' ? 'recordId' : key
    return { url: path + '?' + param + '=' + id, label: 'menu.' + label, id }
  }
}

export function EventCenter() {
  const { t } = useTranslation()
  const [visible, setVisible] = useState(false)
  const [filter, setFilter] = useState('all')
  const { events, unreadCount, addEvent, markAllRead, clear } = useEventStore()
  const attention = events.filter((event) => {
    const tone = severity.get(event.type)
    return tone === 'error' || tone === 'warning'
  })
  const items = filter === 'all' ? events : attention

  // 仪表盘等页面只订阅 store，共享这一个实时连接。
  const connection = useEventStream((event) => {
    addEvent(event)
    const tone = severity.get(event.type)
    // 一份备份可能触发多次自动复制和验证，成功时只更新列表和未读计数。
    if (!tone || visible || event.type === 'verify_success' || event.type === 'replication_success')
      return
    Notification[tone]({
      title: t('events.' + event.type),
      content:
        event.fields?.taskName && typeof event.fields.taskName === 'string'
          ? event.fields.taskName
          : event.title || event.body,
      duration: tone === 'error' ? 6000 : 3500,
    })
  })

  useEffect(() => {
    if (visible && filter === 'all' && unreadCount > 0) markAllRead()
  }, [visible, filter, unreadCount, markAllRead])

  return (
    <>
      <Badge count={unreadCount}>
        <Button
          type="text"
          aria-label={t('menu.events') + ' (' + unreadCount + ')'}
          icon={<IconNotification />}
          onClick={() => {
            setFilter('all')
            setVisible(true)
          }}
        />
      </Badge>
      <Drawer
        visible={visible}
        title={t('menu.events')}
        width="min(460px, 100vw)"
        className="bx-event-center"
        onCancel={() => setVisible(false)}
        footer={
          <div className="bx-event-footer">
            <span>{t('events.scope')}</span>
            <Button
              size="small"
              disabled={!events.length}
              onClick={() => {
                clear()
                setFilter('all')
              }}
            >
              {t('events.clear')}
            </Button>
          </div>
        }
      >
        <div className="bx-event-connection" role="status" data-state={connection}>
          {t('events.' + connection)}
        </div>
        <FilterTabs
          label={t('menu.events')}
          value={filter}
          onChange={setFilter}
          options={[
            { value: 'all', label: t('events.all'), count: events.length },
            { value: 'attention', label: t('events.attention'), count: attention.length },
          ]}
        />
        {!items.length ? (
          <Empty description={t(filter === 'all' ? 'events.empty' : 'events.emptyAttention')} />
        ) : (
          <ol className="bx-event-list">
            {items.map((event) => {
              const tone = severity.get(event.type)
              const target = eventTarget(event)
              return (
                <li key={event.id}>
                  <div className="bx-event-heading">
                    <Tag color={tone ? colors[tone] : 'gray'} size="small">
                      {tone ? t('events.' + event.type) : event.type}
                    </Tag>
                    <time dateTime={event.timestamp}>{formatDateTime(event.timestamp)}</time>
                  </div>
                  {event.title && <div className="bx-event-title">{event.title}</div>}
                  {event.body && <p>{event.body}</p>}
                  {target && (
                    <Link className="bx-link" to={target.url} onClick={() => setVisible(false)}>
                      {t(target.label)} #{target.id}
                    </Link>
                  )}
                </li>
              )
            })}
          </ol>
        )}
      </Drawer>
    </>
  )
}

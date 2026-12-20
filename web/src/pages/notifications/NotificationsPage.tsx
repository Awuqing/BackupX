import { Alert, Button, Input, Message, Modal, Select } from '@arco-design/web-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useSearchParams } from 'react-router-dom'
import { FilterTabs } from '../../components/common/FilterTabs'
import { PageHeading } from '../../components/common/PageHeading'
import { IconPlus, IconRefresh, IconSearch } from '../../components/icons'
import { NotificationFormDrawer } from '../../components/notifications/NotificationFormDrawer'
import { channelEvents, subscriptions } from '../../components/notifications/subscriptions'
import { useLiveQuery } from '../../hooks/useLiveQuery'
import {
  createNotification,
  deleteNotification,
  getNotification,
  listNotifications,
  testNotification,
  testSavedNotification,
  updateNotification,
} from '../../services/notifications'
import { useAuthStore } from '../../stores/auth'
import type {
  NotificationDetail,
  NotificationPayload,
  NotificationSummary,
} from '../../types/notifications'
import { resolveErrorMessage } from '../../utils/error'
import { canWrite, isAdmin } from '../../utils/permissions'
import { RecordPagination } from '../backup-records/RecordControls'
import { changeRecordFilter, positiveId, recordPageSizes } from '../backup-records/record-filters'
import { AlertCoverage } from './AlertCoverage'
import { ChannelTable } from './ChannelTable'
import { LoginDeliveryDrawer } from './LoginDeliveryDrawer'
import './notifications.css'

const events = new Set<string>()
const load = (_: null, signal: AbortSignal) => listNotifications(signal)
const views = ['all', 'enabled', 'disabled', 'unsubscribed'] as const
function matches(item: NotificationSummary, view: (typeof views)[number]) {
  switch (view) {
    case 'enabled':
      return item.enabled
    case 'disabled':
      return !item.enabled
    case 'unsubscribed':
      return !subscriptions(item).length
    default:
      return true
  }
}

export function NotificationsPage() {
  const { t } = useTranslation()
  const user = useAuthStore((state) => state.user)
  const write = canWrite(user)
  const admin = isAdmin(user)
  const [delivery, setDelivery] = useState<NotificationSummary[]>()
  const [params, setParams] = useSearchParams()
  const { result, refresh, error, loading } = useLiveQuery(
    null,
    load,
    events,
    t('notification.loadFailed'),
  )
  const items = result ?? []
  const [editor, setEditor] = useState<{
    source: NotificationDetail | null
    initialEvents?: string[]
  }>()
  const [editing, setEditing] = useState<number>()
  const [saving, setSaving] = useState(false)
  const [testing, setTesting] = useState(false)
  const [action, setAction] = useState<{ type: 'test' | 'delete'; item: NotificationSummary }>()
  const [working, setWorking] = useState(false)
  const detail = useRef<AbortController>()
  useEffect(() => () => detail.current?.abort(), [])

  const keyword = params.get('q') ?? ''
  const view = views.find((value) => value === params.get('view')) ?? 'all'
  const event = channelEvents.find((value) => value === params.get('event'))
  const id = positiveId(params.get('notificationId'))
  const scoped = items.filter(
    (item) =>
      (!id || item.id === id) &&
      (!event || subscriptions(item).includes(event)) &&
      [item.name, item.type, '#' + item.id].some((value) =>
        value.toLowerCase().includes(keyword.trim().toLowerCase()),
      ),
  )
  const filtered = scoped.filter((item) => matches(item, view))
  const size = Number(params.get('pageSize'))
  const pageSize = recordPageSizes.includes(size) ? size : 20
  const page = Math.min(
    positiveId(params.get('page')) ?? 1,
    Math.max(1, Math.ceil(filtered.length / pageSize)),
  )
  function change(values: Record<string, string | number | undefined>) {
    setParams(changeRecordFilter(params, values), { replace: true })
  }
  function create(initialEvents?: string[]) {
    detail.current?.abort()
    setEditing(undefined)
    setEditor({ source: null, initialEvents })
  }
  async function openEdit(id: number) {
    detail.current?.abort()
    const request = new AbortController()
    detail.current = request
    setEditing(id)
    try {
      const source = await getNotification(id, request.signal)
      if (!request.signal.aborted) {
        if (source.loginOtp) {
          refresh()
          Message.warning(t('loginDelivery.protected'))
        } else setEditor({ source })
      }
    } catch (reason) {
      if (!request.signal.aborted)
        Message.error(resolveErrorMessage(reason, t('notification.loadFailed')))
    } finally {
      if (!request.signal.aborted) setEditing(undefined)
    }
  }
  async function save(payload: NotificationPayload, id?: number) {
    if (!write || saving) return
    setSaving(true)
    try {
      if (id) await updateNotification(id, payload)
      else await createNotification(payload)
      Message.success(t('notification.saved'))
      setEditor(undefined)
      refresh()
    } finally {
      setSaving(false)
    }
  }
  async function test(payload: NotificationPayload, id?: number) {
    if (!write || testing) return
    setTesting(true)
    try {
      if (id) await testSavedNotification(id)
      else await testNotification(payload)
      Message.success(t('notification.sent'))
    } finally {
      setTesting(false)
    }
  }
  async function perform() {
    if (!action || !write || working) return
    setWorking(true)
    try {
      if (action.type === 'delete') {
        await deleteNotification(action.item.id)
        Message.success(t('notification.deleted'))
        refresh()
      } else {
        await testSavedNotification(action.item.id)
        Message.success(t('notification.sent'))
      }
      setAction(undefined)
    } catch (reason) {
      Message.error(
        resolveErrorMessage(
          reason,
          t(action.type === 'delete' ? 'notification.deleteFailed' : 'notification.testFailed'),
        ),
      )
    } finally {
      setWorking(false)
    }
  }
  return (
    <div className="bx-page bx-notifications">
      <PageHeading title={t('menu.notifications')} description={t('notification.intro')}>
        <Button icon={<IconRefresh />} loading={loading} onClick={refresh}>
          {t('common.refresh')}
        </Button>
        {admin && (
          <Button disabled={!result || !!editing || loading} onClick={() => setDelivery(items)}>
            {t('loginDelivery.title')}
          </Button>
        )}
        {write && (
          <Button
            type="primary"
            icon={<IconPlus />}
            onClick={() => create(event ? [event] : undefined)}
          >
            {t('notification.addNotification')}
          </Button>
        )}
      </PageHeading>
      {result && <AlertCoverage items={items} create={write ? create : undefined} />}
      <section className="bx-panel">
        <FilterTabs
          label={t('common.status')}
          value={view}
          onChange={(view) => change({ view: view === 'all' ? undefined : view })}
          options={views.map((value) => ({
            value,
            label: t('notification.' + value),
            count: result && scoped.filter((item) => matches(item, value)).length,
          }))}
        />
        <div className="bx-tools">
          <div className="bx-search-field">
            <Input
              allowClear
              aria-label={t('notification.search')}
              prefix={<IconSearch />}
              placeholder={t('notification.search')}
              value={keyword}
              onChange={(q) => change({ q })}
            />
          </div>
          <Select
            style={{ width: 190 }}
            aria-label={t('notification.anyEvent')}
            allowClear
            placeholder={t('notification.anyEvent')}
            value={event}
            onChange={(event) => change({ event })}
            options={channelEvents.map((value) => ({ value, label: t('events.' + value) }))}
          />
          {id && <span className="bx-muted">#{id}</span>}
          {(id || keyword || event || view !== 'all') && (
            <Button onClick={() => setParams({}, { replace: true })}>{t('common.reset')}</Button>
          )}
        </div>
        {error ? (
          <Alert
            type="error"
            content={error}
            action={<Button onClick={refresh}>{t('common.retry')}</Button>}
          />
        ) : (
          <ChannelTable
            items={filtered.slice((page - 1) * pageSize, page * pageSize)}
            loading={loading && !result}
            editing={editing}
            write={write}
            edit={openEdit}
            confirm={(type, item) => setAction({ type, item })}
          />
        )}
        <RecordPagination result={{ page, pageSize, total: filtered.length }} change={change} />
      </section>
      {admin && delivery && (
        <LoginDeliveryDrawer
          channels={delivery}
          close={() => setDelivery(undefined)}
          saved={() => {
            setDelivery(undefined)
            refresh()
          }}
        />
      )}
      {write && editor && (
        <NotificationFormDrawer
          visible
          loading={saving}
          testing={testing}
          initialValue={editor.source}
          initialEvents={editor.initialEvents}
          onCancel={() => setEditor(undefined)}
          onSubmit={save}
          onTest={test}
        />
      )}
      {write && action && (
        <Modal
          visible
          title={t(
            action.type === 'delete' ? 'notification.remove' : 'notification.testNotification',
          )}
          style={{ width: 'min(430px, calc(100vw - 24px))' }}
          confirmLoading={working}
          escToExit={!working}
          maskClosable={false}
          closable={!working}
          onCancel={() => setAction(undefined)}
          onOk={perform}
          okButtonProps={{ status: action.type === 'delete' ? 'danger' : undefined }}
          cancelButtonProps={{ disabled: working }}
          okText={t(action.type === 'delete' ? 'common.delete' : 'notification.send')}
          cancelText={t('common.cancel')}
        >
          {t(action.type === 'delete' ? 'notification.removeHint' : 'notification.savedTest', {
            name: action.item.name,
          })}
        </Modal>
      )}
    </div>
  )
}

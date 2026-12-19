import { Alert, Button, Drawer, Input, Modal, Select, Switch } from '@arco-design/web-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import type {
  NotificationDetail,
  NotificationPayload,
  NotificationType,
} from '../../types/notifications'
import { resolveErrorMessage } from '../../utils/error'
import { ChannelFields } from './ChannelFields'
import { getNotificationFieldConfigs, notificationTypeOptions } from './field-config'
import { SubscriptionPicker } from './SubscriptionPicker'
import {
  deliveryRules,
  needsCredential,
  notificationDraft,
  storedCredential,
} from './subscriptions'
import './notification-form.css'

interface NotificationFormDrawerProps {
  visible: boolean
  loading: boolean
  testing: boolean
  initialValue: NotificationDetail | null
  initialEvents?: string[]
  onCancel: () => void
  onSubmit: (value: NotificationPayload, notificationId?: number) => Promise<void>
  onTest: (value: NotificationPayload, notificationId?: number) => Promise<void>
}

export function NotificationFormDrawer(props: NotificationFormDrawerProps) {
  return props.visible ? <ChannelEditor key={props.initialValue?.id ?? 'new'} {...props} /> : null
}

function ChannelEditor({
  loading,
  testing,
  initialValue,
  initialEvents,
  onCancel,
  onSubmit,
  onTest,
}: NotificationFormDrawerProps) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState(() => notificationDraft(initialValue, initialEvents))
  const [error, setError] = useState('')
  const [confirmTest, setConfirmTest] = useState(false)
  const busy = loading || testing
  const changeKey = needsCredential(initialValue, draft)

  function update(patch: Partial<NotificationPayload>) {
    setDraft((current) => ({ ...current, ...patch }))
    setError('')
  }
  function changeType(type: NotificationType) {
    const config =
      initialValue?.type === type
        ? { ...initialValue.config }
        : type === 'email'
          ? { port: 587 }
          : {}
    update({ type, config })
  }
  function validate() {
    if (!draft.name.trim()) return t('notification.nameRequired')
    for (const field of getNotificationFieldConfigs(draft.type)) {
      const value = draft.config[field.key]
      const present = field.type === 'number' ? Number(value) > 0 : String(value ?? '').trim()
      if (field.required && !present && !storedCredential(initialValue, draft, field.key)) {
        return t('notification.required', { label: t('channelField.' + field.key) })
      }
    }
    if (changeKey) return t('notification.endpoint')
    return ''
  }
  async function submit(test: boolean) {
    if (busy) return
    const problem = test && initialValue ? '' : validate()
    setError(problem)
    if (problem) return
    const payload = { ...draft, name: draft.name.trim() }
    try {
      if (test) await onTest(payload, initialValue?.id)
      else await onSubmit(payload, initialValue?.id)
    } catch (reason) {
      setError(
        resolveErrorMessage(
          reason,
          t(test ? 'notification.testFailed' : 'notification.saveFailed'),
        ),
      )
    } finally {
      setConfirmTest(false)
    }
  }

  return (
    <Drawer
      visible
      width="min(560px, 100vw)"
      title={t(initialValue ? 'notification.editNotification' : 'notification.addNotification')}
      onCancel={onCancel}
      maskClosable={false}
      escToExit={!busy && !confirmTest}
      closable={!busy}
      footer={
        <div className="bx-channel-actions">
          <Button
            disabled={busy}
            loading={testing}
            onClick={() => {
              const problem = initialValue ? '' : validate()
              setError(problem)
              if (!problem) setConfirmTest(true)
            }}
          >
            {t('notification.testNotification')}
          </Button>
          <Button onClick={onCancel} disabled={busy}>
            {t('common.cancel')}
          </Button>
          <Button
            type="primary"
            loading={loading}
            disabled={busy || !!changeKey}
            onClick={() => submit(false)}
          >
            {t('common.save')}
          </Button>
        </div>
      }
    >
      <div className="bx-channel-form">
        <div className="bx-channel-fields">
          <div className="bx-channel-field">
            <span>{t('common.name')} *</span>
            <Input
              aria-label={t('common.name')}
              maxLength={100}
              placeholder={t('notification.placeholder')}
              disabled={busy}
              value={draft.name}
              onChange={(name) => update({ name })}
            />
          </div>
          <div className="bx-channel-field">
            <span>{t('notification.channel')}</span>
            <Select
              aria-label={t('notification.channel')}
              disabled={busy}
              value={draft.type}
              options={[...notificationTypeOptions]}
              onChange={changeType}
            />
          </div>
        </div>
        <div className="bx-actions">
          <Switch
            aria-label={t('notification.enable')}
            checked={draft.enabled}
            disabled={busy}
            onChange={(enabled) => update({ enabled })}
          />
          <span>{t('notification.enable')}</span>
        </div>
        <SubscriptionPicker
          events={draft.eventTypes ?? []}
          disabled={busy}
          onChange={(events) => update(deliveryRules(events))}
        />
        <section>
          <span>{t('notification.connection')}</span>
          <ChannelFields source={initialValue} draft={draft} disabled={busy} update={update} />
          {changeKey && <Alert type="warning" content={t('notification.endpoint')} />}
        </section>
        {error && <Alert type="error" content={error} />}
      </div>
      <Modal
        visible={confirmTest}
        title={t('notification.testNotification')}
        style={{ width: 'min(430px, calc(100vw - 24px))' }}
        okText={t('notification.send')}
        cancelText={t('common.cancel')}
        confirmLoading={testing}
        maskClosable={false}
        escToExit={!testing}
        closable={!testing}
        cancelButtonProps={{ disabled: testing }}
        onCancel={() => setConfirmTest(false)}
        onOk={() => submit(true)}
      >
        {initialValue
          ? t('notification.savedTest', { name: initialValue.name })
          : t('notification.draftTest', { name: draft.name })}
      </Modal>
    </Drawer>
  )
}

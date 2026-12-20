import type {
  NotificationDetail,
  NotificationPayload,
  NotificationSummary,
} from '../../types/notifications'

// 验证成功与复制成功只推送到站内事件流，不在外部订阅列表中。
export const alertEvents = [
  'backup_failed',
  'restore_failed',
  'verify_failed',
  'replication_failed',
  'sla_violation',
  'storage_unhealthy',
  'storage_capacity_warning',
  'agent_outdated',
]
export const successEvents = ['backup_success', 'restore_success']
export const channelEvents = [...alertEvents, ...successEvents]
type Rules = Pick<NotificationSummary, 'eventTypes' | 'onSuccess' | 'onFailure'>

export function subscriptions(channel: Rules) {
  if (channel.eventTypes?.length) return [...new Set(channel.eventTypes)]
  const events: string[] = []
  if (channel.onFailure) events.push('backup_failed')
  if (channel.onSuccess) events.push('backup_success')
  return events
}

export function uncoveredAlerts(items: Array<Rules & { enabled: boolean }>) {
  const covered = new Set(items.filter((item) => item.enabled).flatMap(subscriptions))
  return alertEvents.filter((event) => !covered.has(event))
}

export function deliveryRules(events: string[]) {
  return {
    eventTypes: events,
    onSuccess: events.includes('backup_success'),
    onFailure: events.includes('backup_failed'),
  }
}

export function notificationDraft(
  source: NotificationDetail | null,
  initialEvents = ['backup_failed'],
): NotificationPayload {
  if (!source)
    return { name: '', type: 'webhook', enabled: true, ...deliveryRules(initialEvents), config: {} }
  return {
    name: source.name,
    type: source.type,
    enabled: source.enabled,
    ...deliveryRules(subscriptions(source)),
    config: { ...source.config },
  }
}

export function storedCredential(
  source: NotificationDetail | null,
  draft: NotificationPayload,
  key: string,
) {
  return source?.type === draft.type && source.maskedFields?.includes(key) && !!source.config[key]
}

export function needsCredential(source: NotificationDetail | null, draft: NotificationPayload) {
  if (!source || source.type !== draft.type) return false
  const changed = (field: string) =>
    String(source.config[field] ?? '') !== String(draft.config[field] ?? '')
  const retains = (field: string) =>
    storedCredential(source, draft, field) &&
    draft.config[field] !== null &&
    (!changed(field) || !draft.config[field])
  if (draft.type === 'email') return (changed('host') || changed('port')) && retains('password')
  if (draft.type === 'webhook') return !!draft.config.url && changed('url') && retains('secret')
  return false
}

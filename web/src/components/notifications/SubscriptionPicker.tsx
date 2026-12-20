import { Button, Checkbox } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { alertEvents, channelEvents, successEvents } from './subscriptions'

export function SubscriptionPicker({
  events,
  disabled,
  onChange,
}: {
  events: string[]
  disabled: boolean
  onChange: (events: string[]) => void
}) {
  const { t } = useTranslation()
  const extra = events.filter((event) => !channelEvents.includes(event))
  function set(event: string, checked: boolean) {
    onChange(checked ? [...events, event] : events.filter((value) => value !== event))
  }
  return (
    <fieldset className="bx-subscriptions">
      <legend>{t('notification.events', { count: events.length })}</legend>
      <div className="bx-actions">
        <Button
          size="small"
          disabled={disabled}
          onClick={() => onChange([...alertEvents, ...extra])}
        >
          {t('notification.alertsOnly')}
        </Button>
        <Button
          size="small"
          disabled={disabled}
          onClick={() => onChange([...channelEvents, ...extra])}
        >
          {t('notification.selectAll')}
        </Button>
        <Button size="small" disabled={disabled} onClick={() => onChange([])}>
          {t('notification.clear')}
        </Button>
      </div>
      {[alertEvents, successEvents, extra].map((group) =>
        !group.length ? null : (
          <div className="bx-channel-fields" key={group[0]}>
            {group.map((event) => (
              <Checkbox
                key={event}
                checked={events.includes(event)}
                disabled={disabled}
                onChange={(checked) => set(event, checked)}
              >
                {channelEvents.includes(event) ? t('events.' + event) : event}
              </Checkbox>
            ))}
          </div>
        ),
      )}
      <span className="bx-muted">
        {t(events.length ? 'notification.quiet' : 'notification.noEvents')}
      </span>
    </fieldset>
  )
}

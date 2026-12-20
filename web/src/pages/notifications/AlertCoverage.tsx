import { Button, Tag } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { IconPlus } from '../../components/icons'
import { alertEvents, uncoveredAlerts } from '../../components/notifications/subscriptions'
import type { NotificationSummary } from '../../types/notifications'

export function AlertCoverage({
  items,
  create,
}: {
  items: NotificationSummary[]
  create?: (events: string[]) => void
}) {
  const { t } = useTranslation()
  const missing = uncoveredAlerts(items)
  return (
    <section className="bx-panel">
      <div className="bx-panel-heading">
        <div className="bx-actions">
          <h2>{t('notification.coverage')}</h2>
          <Tag color={missing.length ? 'orange' : 'green'}>
            {alertEvents.length - missing.length} / {alertEvents.length}
          </Tag>
        </div>
        {create && missing.length > 0 && (
          <Button icon={<IconPlus />} onClick={() => create(missing)}>
            {t('notification.fill')}
          </Button>
        )}
      </div>
      <div className="bx-coverage">
        <span className="bx-muted">
          {t(missing.length ? 'notification.missing' : 'notification.covered')}
        </span>
        {!!missing.length && (
          <div className="bx-actions">
            {missing.map((event) => (
              <Tag key={event} color="orange">
                {t('events.' + event)}
              </Tag>
            ))}
          </div>
        )}
      </div>
    </section>
  )
}

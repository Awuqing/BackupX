import { useTranslation } from 'react-i18next'
import { mondayFirst, weekdayKeys } from '../CronInput/schedule-labels'
import type { MaintenanceWindow } from './maintenance-windows'
import './maintenance-windows.css'

function percent(value: string) {
  const [hours, minutes] = value.split(':').map(Number)
  return ((hours * 60 + minutes) / 1440) * 100 + '%'
}

// 跨午夜时服务端按实际触发日匹配，凌晨段仍归所选日。
export function WindowTimeline({ slot }: { slot: MaintenanceWindow }) {
  const { t } = useTranslation()
  const { start, end, days } = slot
  const ranges =
    start < end
      ? [[start, end]]
      : end === '00:00'
        ? [[start, '24:00']]
        : [
            ['00:00', end],
            [start, '24:00'],
          ]
  const daysLabel =
    days.length === 7
      ? t('cron.daily')
      : mondayFirst
          .filter((day) => days.includes(day))
          .map((day) => t(weekdayKeys[day]))
          .join(t('cron.separator'))
  return (
    <div className="bx-window-timeline">
      <div className="bx-window-row">
        <span>{daysLabel}</span>
        <span>{ranges.map(([from, to]) => from + '–' + to).join(t('cron.separator'))}</span>
      </div>
      <div aria-hidden="true" className="bx-window-band">
        {ranges.map(([from, to]) => (
          <span
            key={from}
            style={{ left: percent(from), right: 'calc(100% - ' + percent(to) + ')' }}
          />
        ))}
      </div>
      <div className="bx-window-row bx-window-scale" aria-hidden="true">
        {['00', '06', '12', '18', '24'].map((hour) => (
          <span key={hour}>{hour}</span>
        ))}
      </div>
    </div>
  )
}

import type { TFunction } from 'i18next'
import type { SimpleSchedule } from './simple-schedule'

export const mondayFirst = [1, 2, 3, 4, 5, 6, 0]

export const weekdayKeys = [
  'cron.sun',
  'cron.mon',
  'cron.tue',
  'cron.wed',
  'cron.thu',
  'cron.fri',
  'cron.sat',
]

export function describeCron(schedule: SimpleSchedule, t: TFunction) {
  const { hour, minute, mode, day, weekdays, unit, step } = schedule
  const time = [hour, minute].map((value) => String(value).padStart(2, '0')).join(':')
  switch (mode) {
    case 'weekly':
      return t('cron.everyWeek', {
        days: weekdays.map((value) => t(weekdayKeys[value])).join(t('cron.separator')),
        time,
      })
    case 'monthly':
      return t('cron.everyMonth', { day, time })
    case 'daily':
      return t('cron.everyDay', { time })
    case 'interval':
      if (unit === 'minutes')
        return t(step === 1 ? 'cron.eachMinute' : 'cron.byMinutes', { count: step })
      return t(step === 1 ? 'cron.eachHour' : 'cron.byHours', { count: step, minute })
  }
}

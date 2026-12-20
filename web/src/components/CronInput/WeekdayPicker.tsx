import { Button } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { mondayFirst, weekdayKeys } from './schedule-labels'
import './schedule-editor.css'

interface Props {
  days: number[]
  allowEmpty?: boolean
  onChange: (days: number[]) => void
}

export function WeekdayPicker({ days, allowEmpty, onChange }: Props) {
  const { t } = useTranslation()
  return (
    <div className="bx-schedule-days" role="group" aria-label={t('cron.days')}>
      {mondayFirst.map((value) => {
        const chosen = days.includes(value)
        return (
          <Button
            key={value}
            aria-pressed={chosen}
            type={chosen ? 'primary' : 'secondary'}
            onClick={() => {
              if (!allowEmpty && chosen && days.length === 1) return
              onChange(chosen ? days.filter((item) => item !== value) : [...days, value].sort())
            }}
          >
            {t(weekdayKeys[value])}
          </Button>
        )
      })}
    </div>
  )
}

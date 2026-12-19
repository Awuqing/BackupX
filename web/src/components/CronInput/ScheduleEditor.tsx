import { Alert, Button, Modal, Select } from '@arco-design/web-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  buildSimpleSchedule,
  initialSchedule,
  hourSteps,
  minuteSteps,
  type SimpleSchedule,
} from './simple-schedule'
import { describeCron, weekdayKeys } from './schedule-labels'
import './schedule-editor.css'

const modes = ['daily', 'weekly', 'monthly', 'interval'] as const
const clock = (length: number) =>
  Array.from({ length }, (_, value) => ({ value, label: String(value).padStart(2, '0') }))
const hours = clock(24)
const minutes = clock(60)
const days = Array.from({ length: 31 }, (_, index) => ({
  value: index + 1,
  label: String(index + 1),
}))

interface Props {
  expr: string
  parsed?: SimpleSchedule
  onCancel: () => void
  onApply: (expr: string) => void
}

export function ScheduleEditor({ expr, parsed, onCancel, onApply }: Props) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState(parsed ?? initialSchedule)
  const { mode, weekdays, hour, minute, unit, step, day } = draft
  const advanced = !!expr.trim() && !parsed
  const expression = buildSimpleSchedule(draft)
  const steps = unit === 'hours' ? hourSteps : minuteSteps

  function update(fields: Partial<SimpleSchedule>) {
    setDraft((current) => ({ ...current, ...fields }))
  }

  return (
    <Modal
      title={t('cron.customTitle')}
      visible
      style={{ width: 'min(480px, calc(100vw - 24px))' }}
      onCancel={onCancel}
      onOk={() => onApply(expression)}
      okText={t(advanced ? 'cron.replace' : 'cron.apply')}
      cancelText={t('common.cancel')}
    >
      <div className="bx-schedule-editor">
        {advanced && (
          <Alert
            type="warning"
            content={
              <>
                {t('cron.advanced')}
                <div>{expr}</div>
              </>
            }
          />
        )}
        <div role="group" aria-label={t('cron.frequency')} className="bx-schedule-modes">
          {modes.map((value) => (
            <Button
              key={value}
              aria-pressed={mode === value}
              type={mode === value ? 'primary' : 'secondary'}
              onClick={() => update({ mode: value })}
            >
              {t('cron.' + value)}
            </Button>
          ))}
        </div>
        {mode === 'weekly' && (
          <div className="bx-schedule-days" role="group" aria-label={t('cron.days')}>
            {[1, 2, 3, 4, 5, 6, 0].map((value) => {
              const chosen = weekdays.includes(value)
              return (
                <Button
                  key={value}
                  aria-pressed={chosen}
                  type={chosen ? 'primary' : 'secondary'}
                  onClick={() => {
                    if (chosen && weekdays.length === 1) return
                    update({
                      weekdays: chosen
                        ? weekdays.filter((item) => item !== value)
                        : [...weekdays, value].sort(),
                    })
                  }}
                >
                  {t(weekdayKeys[value])}
                </Button>
              )
            })}
          </div>
        )}
        {mode === 'monthly' && (
          <div className="bx-schedule-field">
            {t('cron.day')}
            <Select
              aria-label={t('cron.day')}
              value={day}
              options={days}
              onChange={(day) => update({ day })}
            />
            {day > 28 && <span className="bx-muted">{t('cron.missingDay')}</span>}
          </div>
        )}
        {mode === 'interval' && (
          <div className="bx-schedule-pair">
            <div className="bx-schedule-field">
              {t('cron.repeat')}
              <Select
                aria-label={t('cron.repeat')}
                value={step}
                options={steps.map((value) => ({ value, label: String(value) }))}
                onChange={(step) => update({ step })}
              />
            </div>
            <div className="bx-schedule-field">
              {t('cron.unit')}
              <Select
                aria-label={t('cron.unit')}
                value={unit}
                options={['hours', 'minutes'].map((value) => ({
                  value,
                  label: t('cron.' + value),
                }))}
                onChange={(unit) => {
                  const choices = unit === 'hours' ? hourSteps : minuteSteps
                  update({ unit, step: choices.includes(step) ? step : 1 })
                }}
              />
            </div>
          </div>
        )}
        {mode !== 'interval' && (
          <div className="bx-schedule-pair" role="group" aria-label={t('cron.at')}>
            <div className="bx-schedule-field">
              {t('cron.hour')}
              <Select
                aria-label={t('cron.hour')}
                value={hour}
                options={hours}
                onChange={(hour) => update({ hour })}
              />
            </div>
            <div className="bx-schedule-field">
              {t('cron.minute')}
              <Select
                aria-label={t('cron.minute')}
                value={minute}
                options={minutes}
                onChange={(minute) => update({ minute })}
              />
            </div>
          </div>
        )}
        {mode === 'interval' && unit === 'hours' && (
          <div className="bx-schedule-field">
            {t('cron.offset')}
            <Select
              aria-label={t('cron.offset')}
              value={minute}
              options={minutes}
              onChange={(minute) => update({ minute })}
            />
          </div>
        )}
        <div role="status" className="bx-schedule-result">
          <span>{describeCron(draft, t)}</span>
          <span className="bx-muted">
            {t('cron.newExpr')} · {expression}
          </span>
        </div>
      </div>
    </Modal>
  )
}

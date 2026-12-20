import { Alert, Button, Input, Modal } from '@arco-design/web-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { WeekdayPicker } from '../CronInput/WeekdayPicker'
import { mondayFirst } from '../CronInput/schedule-labels'
import { IconDelete, IconPlus } from '../icons'
import { WindowTimeline } from './WindowTimeline'
import {
  formatWindows,
  maxWindowLength,
  parseWindows,
  windowError,
  type MaintenanceWindow,
} from './maintenance-windows'
import './maintenance-windows.css'

interface Props {
  value: string
  onChange: (value: string) => void
}

export function MaintenanceWindows({ value, onChange }: Props) {
  const { t } = useTranslation()
  const [editing, setEditing] = useState(false)
  return (
    <div className="bx-window-input">
      <div className="bx-window-row">
        <span>{t('taskForm.windowLabel')}</span>
        <Button size="small" type="outline" aria-haspopup="dialog" onClick={() => setEditing(true)}>
          {t(value.trim() ? 'windows.edit' : 'windows.choose')}
        </Button>
      </div>
      <Input
        allowClear
        maxLength={maxWindowLength}
        value={value}
        aria-label={t('taskForm.windowLabel')}
        placeholder="time=22:00-06:00"
        onChange={onChange}
      />
      <span className="bx-muted">{t('taskForm.windowHint')}</span>
      {editing && (
        <WindowEditor
          value={value}
          onCancel={() => setEditing(false)}
          onChange={(next) => {
            onChange(next)
            setEditing(false)
          }}
        />
      )}
    </div>
  )
}

const presets = [
  { key: 'cron.daily', days: mondayFirst },
  { key: 'windows.weekday', days: [1, 2, 3, 4, 5] },
  { key: 'windows.weekend', days: [6, 0] },
]

function WindowEditor({ value, onCancel, onChange }: Props & { onCancel: () => void }) {
  const { t } = useTranslation()
  const parsed = parseWindows(value)
  const [slots, setSlots] = useState<MaintenanceWindow[]>(() =>
    parsed?.length ? parsed : [{ days: mondayFirst, start: '22:00', end: '06:00' }],
  )
  const [index, setIndex] = useState(0)
  const slot = slots[index]
  const expression = formatWindows(slots)
  const invalidIndex = slots.findIndex((item) => windowError(item))
  const tooLong = expression.length > maxWindowLength
  const invalid = tooLong || invalidIndex >= 0
  const problem = windowError(slot)

  function update(patch: Partial<MaintenanceWindow>) {
    setSlots((items) => items.map((item, i) => (i === index ? { ...item, ...patch } : item)))
  }

  return (
    <Modal
      visible
      title={t('windows.title')}
      style={{ width: 'min(500px, calc(100vw - 24px))' }}
      onCancel={onCancel}
      cancelText={t('common.cancel')}
      okText={t(parsed ? 'windows.apply' : 'windows.replace')}
      okButtonProps={{ disabled: invalid }}
      onOk={() => {
        if (!invalid) onChange(expression)
      }}
    >
      <div className="bx-schedule-editor bx-window-editor">
        {!parsed && (
          <Alert
            type="warning"
            content={
              <>
                {t('windows.unsupported')}
                <div>{value}</div>
              </>
            }
          />
        )}
        <div className="bx-window-options">
          {slots.map((item, i) => (
            <Button
              key={i}
              size="small"
              type={i === index ? 'primary' : 'secondary'}
              status={windowError(item) ? 'danger' : 'default'}
              aria-pressed={i === index}
              aria-label={t('windows.slot', { number: i + 1 })}
              onClick={() => setIndex(i)}
            >
              <span className="bx-window-label">{t('windows.slot', { number: i + 1 })}</span>
              <span className="bx-window-index">{i + 1}</span>
            </Button>
          ))}
          <Button
            size="small"
            type="outline"
            icon={<IconPlus />}
            title={t('windows.add')}
            aria-label={t('windows.add')}
            disabled={invalid}
            onClick={() => {
              setSlots([...slots, { days: mondayFirst, start: '', end: '' }])
              setIndex(slots.length)
            }}
          >
            <span className="bx-window-action">{t('windows.add')}</span>
          </Button>
          {slots.length > 1 && (
            <Button
              size="small"
              type="text"
              icon={<IconDelete />}
              aria-label={t('windows.remove')}
              title={t('windows.remove')}
              status="danger"
              onClick={() => {
                setSlots(slots.filter((_, i) => i !== index))
                setIndex(Math.max(0, index - 1))
              }}
            >
              <span className="bx-window-action">{t('windows.remove')}</span>
            </Button>
          )}
        </div>
        <div className="bx-window-row">
          <div className="bx-window-options">
            {presets.map(({ key, days }) => (
              <Button key={key} size="small" onClick={() => update({ days })}>
                {t(key)}
              </Button>
            ))}
          </div>
        </div>
        <WeekdayPicker allowEmpty days={slot.days} onChange={(days) => update({ days })} />
        <div className="bx-schedule-pair">
          {(['start', 'end'] as const).map((key) => {
            const label = t(key === 'start' ? 'windows.from' : 'windows.to')
            return (
              <label key={key} className="bx-schedule-field">
                {label}
                <Input
                  type="time"
                  aria-label={label}
                  value={slot[key]}
                  onChange={(time) => update({ [key]: time })}
                />
              </label>
            )
          })}
        </div>
        {invalid && (
          <div role="alert" className="bx-form-error">
            {problem
              ? t(problem)
              : tooLong
                ? t('windows.tooLong', { max: maxWindowLength })
                : t('windows.otherError', { number: invalidIndex + 1 })}
          </div>
        )}
        {!problem && (
          <div className="bx-schedule-result" aria-live="polite">
            <WindowTimeline slot={slot} />
            <span className="bx-muted">{t('windows.hours')}</span>
            {slot.start > slot.end && slot.end !== '00:00' && <span>{t('windows.overnight')}</span>}
          </div>
        )}
      </div>
    </Modal>
  )
}

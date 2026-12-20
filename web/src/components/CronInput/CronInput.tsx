import { Button, Input, Space, Typography } from '@arco-design/web-react'
import { useMemo, useState } from 'react'
import type { TFunction } from 'i18next'
import { useTranslation } from 'react-i18next'
import { parseSimpleSchedule } from './simple-schedule'
import { ScheduleEditor } from './ScheduleEditor'
import { describeCron } from './schedule-labels'

export interface CronInputProps {
  value?: string
  allowManual?: boolean
  onChange?: (value: string) => void
}

const DEFAULT_CRON = '0 2 * * *'

// 常用预设
function presets(t: TFunction) {
  return [
    { label: t('cron.dailyAt', { time: '02:00' }), value: DEFAULT_CRON },
    { label: t('cron.dailyAt', { time: '00:00' }), value: '0 0 * * *' },
    { label: t('cron.hoursPreset', { count: 6 }), value: '0 */6 * * *' },
    { label: t('cron.hoursPreset', { count: 12 }), value: '0 */12 * * *' },
    { label: t('cron.weeklyAt'), value: '0 3 * * 0' },
    { label: t('cron.monthStart'), value: '0 2 1 * *' },
    { label: t('cron.halfHour'), value: '*/30 * * * *' },
    { label: t('cron.hourly'), value: '0 * * * *' },
  ]
}

export function CronInput({ value, onChange, allowManual = true }: CronInputProps) {
  const [localExpr, setLocalExpr] = useState('')
  const cronExpr = value ?? localExpr
  const [showCustom, setShowCustom] = useState(false)

  const { t } = useTranslation()
  const parsed = useMemo(() => parseSimpleSchedule(cronExpr), [cronExpr])
  const description = parsed && describeCron(parsed, t)

  const emit = (expr: string) => {
    setLocalExpr(expr)
    onChange?.(expr)
  }

  return (
    <div>
      <Space wrap size="small" style={{ marginBlock: '6px 12px' }}>
        {allowManual && (
          <Button
            size="small"
            aria-pressed={!cronExpr}
            type={!cronExpr ? 'primary' : 'secondary'}
            onClick={() => {
              emit('')
              setShowCustom(false)
            }}
          >
            {t('backup.manual')}
          </Button>
        )}
        {presets(t).map((preset) => (
          <Button
            key={preset.value}
            size="small"
            aria-pressed={cronExpr === preset.value}
            type={cronExpr === preset.value ? 'primary' : 'secondary'}
            onClick={() => {
              emit(preset.value)
              setShowCustom(false)
            }}
          >
            {preset.label}
          </Button>
        ))}
        <Button
          size="small"
          type="outline"
          aria-haspopup="dialog"
          onClick={() => setShowCustom(true)}
        >
          {t('cron.custom')}
        </Button>
      </Space>
      <Input
        allowClear
        maxLength={64}
        aria-label={t(allowManual ? 'cron.backup' : 'cron.verify')}
        value={cronExpr}
        style={{ fontSize: 13, marginBottom: 6 }}
        placeholder={t(allowManual ? 'cron.backupPlaceholder' : 'cron.verifyPlaceholder')}
        onChange={(val) => {
          emit(val)
          setShowCustom(false)
        }}
      />
      {description && (
        <Typography.Paragraph type="secondary" style={{ marginBottom: 6 }}>
          {description}
        </Typography.Paragraph>
      )}
      {showCustom && (
        <ScheduleEditor
          key={cronExpr}
          expr={cronExpr}
          parsed={parsed}
          onCancel={() => setShowCustom(false)}
          onApply={(expr) => {
            emit(expr)
            setShowCustom(false)
          }}
        />
      )}
    </div>
  )
}

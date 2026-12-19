import { Button, Input, Select, Space, Typography } from '@arco-design/web-react'
import { useMemo, useState } from 'react'

export interface CronInputProps {
  value?: string
  allowManual?: boolean
  onChange?: (value: string) => void
}

const DEFAULT_CRON = '0 2 * * *'

// 常用预设
const PRESETS = [
  { label: '每天 02:00', value: '0 2 * * *' },
  { label: '每天 00:00', value: '0 0 * * *' },
  { label: '每 6 小时', value: '0 */6 * * *' },
  { label: '每 12 小时', value: '0 */12 * * *' },
  { label: '每周日 03:00', value: '0 3 * * 0' },
  { label: '每月 1 日 02:00', value: '0 2 1 * *' },
  { label: '每 30 分钟', value: '*/30 * * * *' },
  { label: '每小时整点', value: '0 * * * *' },
]

const HOUR_OPTIONS = Array.from({ length: 24 }, (_, i) => ({
  label: `${String(i).padStart(2, '0')} 时`,
  value: String(i),
}))

const MINUTE_OPTIONS = Array.from({ length: 12 }, (_, i) => ({
  label: `${String(i * 5).padStart(2, '0')} 分`,
  value: String(i * 5),
}))

const WEEKDAY_OPTIONS = [
  { label: '周一', value: '1' },
  { label: '周二', value: '2' },
  { label: '周三', value: '3' },
  { label: '周四', value: '4' },
  { label: '周五', value: '5' },
  { label: '周六', value: '6' },
  { label: '周日', value: '0' },
]

const DAY_OPTIONS = Array.from({ length: 31 }, (_, i) => ({
  label: `${i + 1} 日`,
  value: String(i + 1),
}))

type ScheduleMode = 'daily' | 'weekly' | 'monthly' | 'interval'

// 将 cron 表达式转为自然语言中文描述
function describeCron(expr: string): string {
  const parts = expr.trim().split(/\s+/)
  if (parts.length !== 5) return ''
  const [minute, hour, day, month, week] = parts
  // 复杂表达式交由调度器预览，避免把限定月份或区间错误描述成每天。
  if (
    month !== '*' ||
    !/^(?:\d+|\*\/\d+)$/.test(minute) ||
    !/^(?:\d+|\*|\*\/\d+)$/.test(hour) ||
    !/^(?:\*|\d+)$/.test(day) ||
    !/^(?:\*|[0-6](?:,[0-6])*)$/.test(week)
  )
    return ''
  if (Number(minute) > 59 || Number(hour) > 23 || Number(day) > 31 || Number(day) === 0) return ''
  if ((minute.includes('/') || hour.includes('/') || hour === '*') && (day !== '*' || week !== '*'))
    return ''
  if (minute.includes('/') && hour !== '*') return ''

  // 每 N 分钟
  if (minute.includes('/') && hour === '*' && day === '*' && week === '*') {
    return `每 ${minute.split('/')[1]} 分钟执行一次`
  }
  // 每 N 小时
  if (minute !== '*' && hour.includes('/') && day === '*' && week === '*') {
    return `每 ${hour.split('/')[1]} 小时执行一次（在第 ${minute} 分）`
  }
  // 每小时
  if (minute !== '*' && hour === '*' && day === '*' && week === '*') {
    return `每小时的第 ${minute} 分执行`
  }

  const hh = hour.padStart(2, '0')
  const mm = minute.padStart(2, '0')
  const time = `${hh}:${mm}`

  // 每周某天
  if (day === '*' && week !== '*') {
    const weekNames: Record<string, string> = {
      '0': '日',
      '1': '一',
      '2': '二',
      '3': '三',
      '4': '四',
      '5': '五',
      '6': '六',
      '7': '日',
    }
    const days = week
      .split(',')
      .map((w) => `周${weekNames[w] || w}`)
      .join('、')
    return `每${days} ${time} 执行`
  }
  // 每月某日
  if (day !== '*' && week === '*') {
    return `每月 ${day} 日 ${time} 执行`
  }
  // 每天
  if (day === '*' && week === '*' && hour !== '*' && !hour.includes('/')) {
    return `每天 ${time} 执行`
  }

  return ''
}

export function CronInput({ value, onChange, allowManual = true }: CronInputProps) {
  const [localExpr, setLocalExpr] = useState('')
  const cronExpr = value ?? localExpr
  const [showCustom, setShowCustom] = useState(false)

  // 自定义模式的状态
  const [mode, setMode] = useState<ScheduleMode>('daily')
  const [customHour, setCustomHour] = useState('2')
  const [customMinute, setCustomMinute] = useState('0')
  const [customWeekdays, setCustomWeekdays] = useState<string[]>(['0'])
  const [customDay, setCustomDay] = useState('1')
  const [customInterval, setCustomInterval] = useState('6')

  const description = useMemo(() => describeCron(cronExpr), [cronExpr])

  const emit = (expr: string) => {
    setLocalExpr(expr)
    onChange?.(expr)
  }

  // 从自定义选择器构建 cron
  const buildCustomCron = (
    m: ScheduleMode,
    h: string,
    min: string,
    weekdays: string[],
    day: string,
    interval: string,
  ) => {
    switch (m) {
      case 'daily':
        return `${min} ${h} * * *`
      case 'weekly':
        return `${min} ${h} * * ${weekdays.slice().sort().join(',') || '0'}`
      case 'monthly':
        return `${min} ${h} ${day} * *`
      case 'interval':
        return `0 */${interval} * * *`
      default:
        return DEFAULT_CRON
    }
  }

  const handleCustomChange = (updates: {
    mode?: ScheduleMode
    hour?: string
    minute?: string
    weekdays?: string[]
    day?: string
    interval?: string
  }) => {
    const m = updates.mode ?? mode
    const h = updates.hour ?? customHour
    const min = updates.minute ?? customMinute
    const w = updates.weekdays ?? customWeekdays
    const d = updates.day ?? customDay
    const iv = updates.interval ?? customInterval

    if (updates.mode !== undefined) setMode(m)
    if (updates.hour !== undefined) setCustomHour(h)
    if (updates.minute !== undefined) setCustomMinute(min)
    if (updates.weekdays !== undefined) setCustomWeekdays(w)
    if (updates.day !== undefined) setCustomDay(d)
    if (updates.interval !== undefined) setCustomInterval(iv)

    emit(buildCustomCron(m, h, min, w, d, iv))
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
            仅手动执行
          </Button>
        )}
        {PRESETS.map((preset) => (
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
          aria-expanded={showCustom}
          onClick={() => setShowCustom((current) => !current)}
        >
          {showCustom ? '收起自定义' : '自定义'}
        </Button>
      </Space>
      <Input
        allowClear
        maxLength={64}
        aria-label={allowManual ? '备份 Cron' : '验证 Cron'}
        value={cronExpr}
        style={{ fontFamily: 'monospace', fontSize: 13, marginBottom: 6 }}
        placeholder={
          allowManual ? '留空仅手动执行，或输入 Cron 表达式' : '请选择预设或输入验证 Cron'
        }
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
      {/* 自定义选择器 */}
      {showCustom && (
        <div style={{ padding: '12px 16px', background: 'var(--color-fill-1)', borderRadius: 4 }}>
          <Space size="small" wrap style={{ marginBottom: 12 }}>
            <Button
              size="small"
              type={mode === 'daily' ? 'primary' : 'text'}
              onClick={() => handleCustomChange({ mode: 'daily' })}
            >
              每天
            </Button>
            <Button
              size="small"
              type={mode === 'weekly' ? 'primary' : 'text'}
              onClick={() => handleCustomChange({ mode: 'weekly' })}
            >
              每周
            </Button>
            <Button
              size="small"
              type={mode === 'monthly' ? 'primary' : 'text'}
              onClick={() => handleCustomChange({ mode: 'monthly' })}
            >
              每月
            </Button>
            <Button
              size="small"
              type={mode === 'interval' ? 'primary' : 'text'}
              onClick={() => handleCustomChange({ mode: 'interval' })}
            >
              间隔
            </Button>
          </Space>

          {mode === 'interval' ? (
            <Space align="center" wrap>
              <Typography.Text>每</Typography.Text>
              <Select
                size="small"
                value={customInterval}
                style={{ width: 80 }}
                options={[
                  { label: '1', value: '1' },
                  { label: '2', value: '2' },
                  { label: '3', value: '3' },
                  { label: '4', value: '4' },
                  { label: '6', value: '6' },
                  { label: '8', value: '8' },
                  { label: '12', value: '12' },
                ]}
                onChange={(val) => handleCustomChange({ interval: val })}
              />
              <Typography.Text>小时执行一次</Typography.Text>
            </Space>
          ) : (
            <>
              {mode === 'weekly' && (
                <div style={{ marginBottom: 8 }}>
                  <Space wrap size="mini">
                    {WEEKDAY_OPTIONS.map((opt) => (
                      <Button
                        key={opt.value}
                        size="mini"
                        type={customWeekdays.includes(opt.value) ? 'primary' : 'secondary'}
                        onClick={() => {
                          const next = customWeekdays.includes(opt.value)
                            ? customWeekdays.filter((v) => v !== opt.value)
                            : [...customWeekdays, opt.value]
                          handleCustomChange({ weekdays: next.length > 0 ? next : [opt.value] })
                        }}
                      >
                        {opt.label}
                      </Button>
                    ))}
                  </Space>
                </div>
              )}
              {mode === 'monthly' && (
                <div style={{ marginBottom: 8 }}>
                  <Space align="center" wrap>
                    <Typography.Text>每月</Typography.Text>
                    <Select
                      size="small"
                      value={customDay}
                      style={{ width: 90 }}
                      options={DAY_OPTIONS}
                      onChange={(val) => handleCustomChange({ day: val })}
                    />
                  </Space>
                </div>
              )}
              <Space align="center" wrap>
                <Typography.Text>执行时间</Typography.Text>
                <Select
                  size="small"
                  value={customHour}
                  style={{ width: 90 }}
                  options={HOUR_OPTIONS}
                  onChange={(val) => handleCustomChange({ hour: val })}
                />
                <Typography.Text>:</Typography.Text>
                <Select
                  size="small"
                  value={customMinute}
                  style={{ width: 90 }}
                  options={MINUTE_OPTIONS}
                  onChange={(val) => handleCustomChange({ minute: val })}
                />
              </Space>
            </>
          )}
          <div style={{ marginTop: 8 }}>
            <Button
              size="small"
              onClick={() => {
                handleCustomChange({})
                setShowCustom(false)
              }}
            >
              应用自定义时间
            </Button>
          </div>
        </div>
      )}
    </div>
  )
}

export const minuteSteps = [1, 2, 3, 4, 5, 6, 10, 12, 15, 20, 30]
export const hourSteps = [1, 2, 3, 4, 6, 8, 12]

export interface SimpleSchedule {
  mode: 'daily' | 'weekly' | 'monthly' | 'interval'
  hour: number
  minute: number
  day: number
  weekdays: number[]
  unit: 'minutes' | 'hours'
  step: number
}

export function initialSchedule(): SimpleSchedule {
  return { mode: 'daily', hour: 2, minute: 0, day: 1, weekdays: [0], unit: 'hours', step: 6 }
}

function intervalStep(field: string, choices: number[]) {
  if (field === '*') return 1
  const match = /^\*\/(\d{1,2})$/.exec(field)
  if (!match) return undefined
  const step = Number(match[1])
  return choices.includes(step) ? step : undefined
}

// 只回填可由选择器无损表达的五段式计划。步长会在整点或午夜重置，
// 例如 */7 分钟不能解释为每隔 7 分钟。其余表达式用服务端预览。
export function parseSimpleSchedule(expr: string): SimpleSchedule | undefined {
  const parts = expr.trim().split(/\s+/)
  if (parts.length !== 5) return
  const [minute, hour, day, month, week] = parts
  if (month !== '*') return
  const schedule = initialSchedule()
  if (day === '*' && week === '*') {
    const minutes = intervalStep(minute, minuteSteps)
    if (minutes && hour === '*') {
      return { ...schedule, mode: 'interval', unit: 'minutes', step: minutes }
    }
    const hours = intervalStep(hour, hourSteps)
    if (hours && /^\d{1,2}$/.test(minute) && Number(minute) < 60) {
      return { ...schedule, mode: 'interval', minute: Number(minute), step: hours }
    }
  }
  if (
    !/^\d{1,2}$/.test(minute) ||
    Number(minute) > 59 ||
    !/^\d{1,2}$/.test(hour) ||
    Number(hour) > 23
  )
    return
  schedule.hour = Number(hour)
  schedule.minute = Number(minute)
  if (day === '*' && week === '*') return schedule
  if (day === '*' && /^[0-6](,[0-6])*$/.test(week)) {
    return {
      ...schedule,
      mode: 'weekly',
      weekdays: Array.from(new Set(week.split(',').map(Number))),
    }
  }
  if (week === '*' && /^\d{1,2}$/.test(day) && Number(day) >= 1 && Number(day) <= 31) {
    return { ...schedule, mode: 'monthly', day: Number(day) }
  }
}

export function buildSimpleSchedule(schedule: SimpleSchedule) {
  const { mode, hour, minute, weekdays, day, unit, step } = schedule
  switch (mode) {
    case 'weekly':
      return `${minute} ${hour} * * ${weekdays.slice().sort().join(',')}`
    case 'monthly':
      return `${minute} ${hour} ${day} * *`
    case 'daily':
      return `${minute} ${hour} * * *`
    case 'interval': {
      const part = step === 1 ? '*' : '*/' + step
      return unit === 'minutes' ? part + ' * * * *' : `${minute} ${part} * * *`
    }
  }
}

import { mondayFirst as week } from '../CronInput/schedule-labels'

export interface MaintenanceWindow {
  days: number[]
  start: string
  end: string
}

export const maxWindowLength = 500
const names = ['sunday', 'monday', 'tuesday', 'wednesday', 'thursday', 'friday', 'saturday']

function dayNumber(token: string) {
  const day = token.trim().toLowerCase()
  return names.findIndex(
    (name, index) => day === name || day === name.slice(0, 3) || day === String(index),
  )
}

function clock(value: string) {
  const match = /^(\d{1,2})\s*:\s*(\d{1,2})$/.exec(value.trim())
  if (!match || Number(match[1]) > 23 || Number(match[2]) > 59) return
  return match[1].padStart(2, '0') + ':' + match[2].padStart(2, '0')
}

// 与服务端 window.go 的校验保持一致。任意一段无法识别时保留整条原文。
export function parseWindows(value: string): MaintenanceWindow[] | undefined {
  if (!value.trim()) return []
  const result: MaintenanceWindow[] = []
  for (const segment of value.split(';')) {
    if (!segment.trim()) continue
    let days: number[] | undefined
    let start: string | undefined
    let end: string | undefined
    for (const part of segment.split(',')) {
      const field = part.trim()
      if (!field) continue
      if (field.startsWith('days=') && !days) {
        const selected = field.slice(5).split('|').map(dayNumber)
        if (selected.includes(-1)) return
        days = week.filter((day) => selected.includes(day))
      } else if (field.startsWith('time=') && !start) {
        const hours = field.slice(5).split('-')
        if (hours.length !== 2) return
        start = clock(hours[0])
        end = clock(hours[1])
        if (!start || !end || start === end) return
      } else {
        return
      }
    }
    if (!start || !end) return
    result.push({ days: days ?? [...week], start, end })
  }
  return result.length ? result : undefined
}

export function windowError({ days, start, end }: MaintenanceWindow) {
  if (!days.length) return 'windows.needDay'
  if (!clock(start) || !clock(end)) return 'windows.needTime'
  if (clock(start) === clock(end)) return 'windows.sameTime'
}

export function formatWindows(windows: MaintenanceWindow[]) {
  return windows
    .map(({ days, start, end }) => {
      const selected = week.filter((day) => days.includes(day))
      const tokens = selected.map((day) => names[day].slice(0, 3))
      const prefix = tokens.length === week.length ? '' : 'days=' + tokens.join('|') + ','
      return prefix + 'time=' + start + '-' + end
    })
    .join(';')
}

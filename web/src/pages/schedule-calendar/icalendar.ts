import type { CalendarRow } from './calendar'
import type { ScheduleKind } from '../../types/schedule-calendar'

function timestamp(date: string) {
  return new Date(date).toISOString().slice(0, 19).replace(/[-:]/g, '') + 'Z'
}

function escapeText(value: string) {
  return value
    .replace(/[\\,;]/g, '\\$&')
    .replace(/\r\n|\r|\n/g, '\\n')
    .replace(/\p{Cc}/gu, ' ')
}

// RFC 5545 §3.1 的 75 字节限制包含续行空格，分行不能切断多字节字符。
function fold(line: string) {
  let length = 0
  let result = ''
  for (const char of line) {
    const code = char.codePointAt(0)!
    const size = code <= 0x7f ? 1 : code <= 0x7ff ? 2 : code <= 0xffff ? 3 : 4
    if (length + size > 75) {
      result += '\r\n '
      length = 1
    }
    result += char
    length += size
  }
  return result
}

// 每个文件都是独立快照。随机标识避免不同站点的任务编号冲突，不写入站点地址和节点信息。
export function calendarFile(
  rows: CalendarRow[],
  generatedAt: string,
  labels: Record<ScheduleKind, string>,
) {
  const snapshot = Array.from(crypto.getRandomValues(new Uint32Array(3)), (n) =>
    n.toString(16).padStart(8, '0'),
  ).join('')
  const stamp = 'DTSTAMP:' + timestamp(generatedAt)
  const lines = [
    'BEGIN:VCALENDAR',
    'VERSION:2.0',
    'PRODID:-//BackupX//Schedule Calendar//EN',
    'CALSCALE:GREGORIAN',
  ]
  for (const row of rows) {
    if (row.outsideWindow) continue
    const start = timestamp(row.at)
    lines.push(
      'BEGIN:VEVENT',
      fold(
        'UID:' + snapshot + '-' + row.taskId + '-' + row.kind + '-' + start + '@backupx.invalid',
      ),
      stamp,
      'DTSTART:' + start,
      fold('SUMMARY:' + escapeText(labels[row.kind] + ' · ' + row.task.name)),
      'STATUS:TENTATIVE',
      'TRANSP:TRANSPARENT',
      'CLASS:PRIVATE',
      'END:VEVENT',
    )
  }
  lines.push('END:VCALENDAR', '')
  return lines.join('\r\n')
}

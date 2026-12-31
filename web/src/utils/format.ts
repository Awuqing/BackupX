export function formatUtcTime(value?: string) {
  if (!value || !Number.isFinite(Date.parse(value))) return '—'
  return new Date(value).toISOString().slice(0, 19).replace('T', ' ')
}

export function formatDateTime(value?: string | Date | null) {
  if (!value) {
    return '-'
  }
  const date = value instanceof Date ? value : new Date(value)
  if (Number.isNaN(date.getTime())) {
    return '-'
  }
  return new Intl.DateTimeFormat('zh-CN', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  }).format(date)
}

export function formatBytes(value?: number | null) {
  if (!value || value <= 0) {
    return '0 B'
  }
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let current = value
  let index = 0
  while (current >= 1024 && index < units.length - 1) {
    current /= 1024
    index += 1
  }
  const digits = current >= 10 || index === 0 ? 0 : 1
  const formatted = current.toFixed(digits).replace(/\.0$/, '')
  return `${formatted} ${units[index]}`
}

export function formatPercent(value?: number | null) {
  if (typeof value !== 'number' || Number.isNaN(value)) {
    return '0%'
  }
  // 占比不足 0.1% 或达到 99.5% 时，避免把部分占比显示为零或全部。
  if ((value > 0 && value < 0.001) || (value >= 0.995 && value < 1)) {
    return displayRate(value)
  }
  return `${(value * 100).toFixed(value >= 0.1 ? 0 : 1)}%`
}

export function formatDuration(seconds?: number | null, language = 'zh-CN') {
  const total = Math.max(0, Math.floor(seconds ?? 0))
  const days = Math.floor(total / 86400)
  const hours = Math.floor(total / 3600) % 24
  const minutes = Math.floor(total / 60) % 60
  const units = language.startsWith('en') ? ['d', 'h', 'm', 's'] : [' 天', ' 小时', ' 分', ' 秒']
  const values = [days, hours, minutes, total % 60]
  const start = days ? 0 : hours ? 1 : minutes ? 2 : 3
  return values
    .slice(start)
    .map((value, index) => value + units[start + index])
    .join(' ')
}

// 非零的失败率即使小于显示精度，也不能显示成全部成功。
export function displayRate(rate?: number | null) {
  if (rate == null) return '—'
  if (rate > 0.999 && rate < 1) return '>99.9%'
  if (rate > 0 && rate < 0.001) return '<0.1%'
  return (rate * 100).toFixed(1) + '%'
}

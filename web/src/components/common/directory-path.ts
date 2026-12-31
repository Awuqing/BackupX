// 路径使用执行节点的分隔符。Linux 文件名中允许反斜杠。
function pathParts(path: string) {
  const windows = /^[A-Za-z]:[\\/]/.test(path) || path.startsWith('\\')
  const value = windows ? path.replace(/\//g, '\\') : path
  const separator = windows ? '\\' : '/'
  const root = value.match(/^(?:[A-Za-z]:\\|\\\\[^\\]+\\[^\\]+\\?|[/\\])/)?.[0] ?? ''
  const parts = value.slice(root.length).split(separator).filter(Boolean)
  return { root, separator, parts, value }
}

// 恢复路径必须指明卷或共享名。仅以一个反斜杠开头的路径依赖当前驱动器。
export function absolutePathParts(path: string) {
  const parsed = pathParts(path.startsWith('//') ? path.replace(/\//g, '\\') : path)
  const { root, parts } = parsed
  if (
    !root ||
    root === '\\' ||
    root.includes('..') ||
    root.split('\\').some((part) => part === '.' || part === '?') ||
    parts.includes('..') ||
    path.includes('\0')
  )
    return null
  return parsed
}

export function parentDirectory(path: string) {
  const { root, parts, separator } = pathParts(path)
  if (!root || !parts.length) return null
  return root + parts.slice(0, -1).join(separator)
}

export function startDirectory(value: string, file: boolean) {
  const { root, parts, separator } = pathParts(value.trim())
  if (!root || parts.some((part) => part === '.' || part === '..')) return '/'
  if (file) parts.pop()
  return root + parts.join(separator)
}

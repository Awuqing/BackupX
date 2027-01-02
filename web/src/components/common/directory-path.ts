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
export function absolutePathParts(path: string, nodeOS?: string) {
  // 双斜杠在 POSIX 和 Windows 上含义不同。旧版服务没有节点系统信息时沿用路径推断。
  const windows = nodeOS ? nodeOS.toLowerCase() === 'windows' : path.startsWith('//')
  if (nodeOS && !windows && !path.startsWith('/')) return null
  const parsed = pathParts(windows ? path.replace(/\//g, '\\') : path)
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
  // 与执行端 filepath.Clean 一致，先移除单点目录，再求源目录的父路径。
  // 保留未清理的 value，供 SQLite 检查输入是否已经是规范路径。
  return { ...parsed, parts: parts.filter((part) => part !== '.') }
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

import { http } from './http'

// 小型导出统一使用带认证的客户端和 Blob 下载，备份文件仍走流式下载。
export async function downloadExport(path: string, params: object, fallback: string) {
  const response = await http.get<Blob>(path, { params, responseType: 'blob', timeout: 60000 })
  const header = String(response.headers['content-disposition'] ?? '')
  const filename = header.match(/filename="?([^";/\\]+)"?(?:;|$)/i)?.[1] || fallback
  saveBlob(response.data, filename)
}

// 给浏览器留出处理下载的时间，随后释放文件引用。
export function saveBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  try {
    link.href = url
    link.download = filename
    document.body.appendChild(link)
    link.click()
  } finally {
    link.remove()
    window.setTimeout(() => URL.revokeObjectURL(url), 1000)
  }
}

import axios from 'axios'
import type { BackupRecordSummary } from '../types/backup-records'
import { http } from './http'

type Archive = Pick<BackupRecordSummary, 'id' | 'fileName' | 'fileSize' | 'backupKind'>
type SaveWindow = Window & {
  showSaveFilePicker?: (options: { suggestedName: string }) => Promise<FileSystemFileHandle>
}

export interface DownloadProgress {
  loaded: number
  total?: number
}
export class DownloadError extends Error {
  constructor(readonly kind: 'picker' | 'length' | 'content') {
    super(kind)
  }
}

function artifactName(record: Archive) {
  if (record.backupKind === 'repository') return `backupx-record-${record.id}.tar`
  const name = record.fileName?.split(/[/\\]/).pop()?.trim()
  return !name || name === '.' || name === '..' ? `backupx-record-${record.id}.bin` : name
}

function responseLength(headers: Record<string, unknown>) {
  // 代理压缩时响应长度是编码后的字节数，浏览器交付的是解码后的数据。
  if (headers['content-encoding'] && headers['content-encoding'] !== 'identity') return undefined
  const length = Number(headers['content-length'])
  return Number.isSafeInteger(length) && length > 0 ? length : undefined
}

function checkLength(bytes: number, expected?: number) {
  if (bytes === 0 || (expected && bytes !== expected)) throw new DownloadError('length')
}

// 文件系统写入流只有在正常关闭后才提交。在关闭前校验长度，取消或截断会中止写入。
function measureDownload(total: number | undefined, report: (progress: DownloadProgress) => void) {
  let loaded = 0
  let lastUpdate = -Infinity
  return new TransformStream<Uint8Array, Uint8Array>({
    transform(chunk, controller) {
      loaded += chunk.byteLength
      if (total && loaded > total) throw new DownloadError('length')
      const now = performance.now()
      if (now - lastUpdate >= 150) {
        report({ loaded, total })
        lastUpdate = now
      }
      controller.enqueue(chunk)
    },
    flush() {
      checkLength(loaded, total)
      report({ loaded, total })
    },
  })
}

function saveBlob(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob)
  try {
    const link = document.createElement('a')
    link.href = url
    link.download = name
    link.click()
  } finally {
    window.setTimeout(() => URL.revokeObjectURL(url), 1000)
  }
}

export async function saveBackupArchive(
  record: Archive,
  signal: AbortSignal,
  report: (progress: DownloadProgress) => void,
  compatibility = false,
) {
  const name = artifactName(record)
  const browser = window as SaveWindow
  let handle: FileSystemFileHandle | undefined
  signal.throwIfAborted()
  if (!compatibility && browser.showSaveFilePicker && typeof TransformStream !== 'undefined') {
    // 文件选择器依赖用户点击提供的临时权限，不能先等待网络请求。
    try {
      handle = await browser.showSaveFilePicker({ suggestedName: name })
    } catch (error) {
      if (error && typeof error === 'object' && 'name' in error && error.name === 'AbortError')
        return 'cancelled'
      throw new DownloadError('picker')
    }
    signal.throwIfAborted()
  }
  const size =
    record.backupKind !== 'repository' && record.fileSize > 0 ? record.fileSize : undefined
  const path = `/backup/records/${record.id}/download`
  const request = {
    signal,
    adapter: 'fetch',
    timeout: 0,
    fetchOptions: { redirect: 'error', cache: 'no-store' },
  } as const
  report({ loaded: 0, total: size })
  if (!handle) {
    const { data, headers } = await http.get<Blob>(path, {
      ...request,
      responseType: 'blob',
      onDownloadProgress: ({ loaded, total }) => report({ loaded, total: size || total }),
    })
    signal.throwIfAborted()
    if (data.type.split(';')[0] !== 'application/octet-stream') throw new DownloadError('content')
    checkLength(data.size, size || responseLength(headers))
    saveBlob(data, name)
    return 'browser'
  }

  let stream: ReadableStream<Uint8Array> | undefined
  try {
    const response = await http.get<ReadableStream<Uint8Array>>(path, {
      ...request,
      responseType: 'stream',
    })
    stream = response.data
    if (String(response.headers['content-type']).split(';')[0] !== 'application/octet-stream') {
      throw new DownloadError('content')
    }
    const total = size || responseLength(response.headers)
    signal.throwIfAborted()
    const measured = measureDownload(total, report)
    const dest = await handle.createWritable().catch(() => {
      throw new DownloadError('picker')
    })
    await stream.pipeThrough(measured).pipeTo(dest, { signal })
    return 'saved'
  } catch (error) {
    // HTTP 拒绝、目标无写权限等发生在接管流之前的错误也要终止上游请求。
    if (axios.isAxiosError(error)) stream ??= error.response?.data
    if (stream?.cancel && !stream.locked) await stream.cancel().catch(() => undefined)
    throw error
  }
}

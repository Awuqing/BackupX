import type { GoogleDriveAuthStartResult } from '../../types/storage-targets'

export function validDriveLink(link: GoogleDriveAuthStartResult) {
  try {
    const url = new URL(link.authUrl)
    return Boolean(
      url.origin === 'https://accounts.google.com' &&
      !url.username &&
      !url.password &&
      url.searchParams.get('state') &&
      link.flowId &&
      Number.isFinite(Date.parse(link.expiresAt)),
    )
  } catch {
    return false
  }
}

// 每个授权链接对应独立频道。消息只包含已保存的目标编号，接收方再从 API 核对。
function openChannel(flowId: string) {
  if (!flowId || typeof BroadcastChannel === 'undefined') return null
  try {
    return new BroadcastChannel('backupx-drive-' + flowId)
  } catch {
    return null
  }
}

export function announceDriveTarget(flowId: string, targetId: number) {
  const channel = openChannel(flowId)
  if (!channel) return
  try {
    channel.postMessage(targetId)
  } catch {
    // 保存已完成。浏览器禁止跨标签通信时，仍可在结果页查看目标。
  } finally {
    channel.close()
  }
}

export function listenForDriveTarget(flowId: string, onSaved: (targetId: number) => void) {
  const channel = openChannel(flowId)
  if (!channel) return null
  channel.onmessage = ({ data }) => {
    if (typeof data === 'number' && Number.isSafeInteger(data) && data > 0) onSaved(data)
  }
  return () => channel.close()
}

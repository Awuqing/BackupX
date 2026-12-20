import type { BackupTaskPayload } from '../../types/backup-tasks'

type Login = Pick<
  BackupTaskPayload,
  'type' | 'dbHost' | 'dbPort' | 'dbUser' | 'dbName' | 'nodeId' | 'nodePoolTag' | 'extraConfig'
>

// 与服务端 sameDatabaseLogin 保持一致。更换连接、实例或执行节点后不再保留旧密码。
export function sameDatabaseLogin(old: Login, next: Login) {
  if (
    old.type !== next.type ||
    old.dbHost.trim() !== next.dbHost.trim() ||
    old.dbPort !== next.dbPort ||
    old.dbUser.trim() !== next.dbUser.trim() ||
    (old.nodeId ?? 0) !== (next.nodeId ?? 0) ||
    (old.nodePoolTag ?? '').trim() !== (next.nodePoolTag ?? '').trim()
  )
    return false
  if (old.type === 'sqlserver') {
    return (
      (old.extraConfig?.instanceName ?? '') === (next.extraConfig?.instanceName ?? '') &&
      (old.extraConfig?.trustServerCertificate ?? false) ===
        (next.extraConfig?.trustServerCertificate ?? false)
    )
  }
  if (old.type === 'saphana') {
    return (
      (old.extraConfig?.viaSystemDB === true) === (next.extraConfig?.viaSystemDB === true) &&
      (old.extraConfig?.viaSystemDB === true || old.dbName.trim() === next.dbName.trim()) &&
      String(old.extraConfig?.instanceNumber ?? '').trim() ===
        String(next.extraConfig?.instanceNumber ?? '').trim()
    )
  }
  return true
}

export function hasDatabasePassword(value?: string) {
  const password = value?.trim()
  return !!password && password !== '********'
}

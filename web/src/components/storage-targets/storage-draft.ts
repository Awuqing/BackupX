import type {
  StorageConfig,
  StorageTargetDetail,
  StorageTargetPayload,
} from '../../types/storage-targets'

const mask = '********'
const objectStorage = [
  'endpoint',
  'bucket',
  'region',
  'accessKeyId',
  'forcePathStyle',
  'internalNetwork',
]
const identityFields: Record<string, string[]> = {
  local_disk: [],
  ftp: ['host', 'port', 'username', 'useTLS'],
  webdav: ['endpoint', 'username'],
  s3: objectStorage,
  aliyun_oss: objectStorage,
  tencent_cos: objectStorage,
  qiniu_kodo: objectStorage,
  google_drive: ['clientId'],
}

// 与服务端的 storageConnectionChanged 一致。动态后端的连接参数未知，按新连接处理。
function affectsConnection(type: string, key: string) {
  const keys = identityFields[type]
  return Array.isArray(keys)
    ? keys.includes(key)
    : !['root', 'pass', 'password', 'key_file_pass'].includes(key)
}

export function hasStoredValue(initial: StorageTargetDetail | null, key: string) {
  return !!initial?.maskedFields?.includes(key) && initial.config[key] === mask
}

export function usesStoredValue(
  initial: StorageTargetDetail | null,
  config: StorageConfig,
  key: string,
) {
  const value = config[key]
  return hasStoredValue(initial, key) && (value === mask || value === '' || value === undefined)
}

export function connectionReview(initial: StorageTargetDetail | null, draft: StorageTargetPayload) {
  const { config, type } = draft
  if (!initial || initial.type !== type) return { saved: false, changed: false, pending: [] }
  const differs = Object.keys(config).filter((key) => {
    if (usesStoredValue(initial, config, key)) return false
    if (type === 'ftp' && key === 'port')
      return Number(config.port || 21) !== Number(initial.config.port || 21)
    return config[key] !== initial.config[key]
  })
  const changed = differs.some((key) => affectsConnection(type, key))
  const pending = changed
    ? (initial.maskedFields ?? []).filter((key) => usesStoredValue(initial, config, key))
    : []
  return { saved: !differs.length, changed, pending }
}

export function updateStorageOption(
  draft: StorageTargetPayload,
  key: string,
  value: StorageConfig[string],
  passwordKeys: string[],
) {
  const config = { ...draft.config, [key]: value }
  if (
    affectsConnection(draft.type, key) &&
    !passwordKeys.includes(key) &&
    value !== draft.config[key]
  ) {
    for (const secret of passwordKeys) {
      // 不把已经输入的密码随下一次主机、账号或桶变更带走。保留用户明确清除的空值。
      if (config[secret] && config[secret] !== mask) config[secret] = ''
    }
  }
  return { ...draft, config }
}

export function isMask(value: StorageConfig[string]) {
  return value === mask
}

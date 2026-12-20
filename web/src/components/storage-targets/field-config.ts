import i18n from '../../i18n'
import type { TFunction } from 'i18next'
import type { StorageTargetFieldConfig, StorageTargetType } from '../../types/storage-targets'

// ---------------------------------------------------------------------------
// 内置类型的静态字段配置
// ---------------------------------------------------------------------------

const BUILTIN_FIELD_CONFIG: Record<string, (t: TFunction) => StorageTargetFieldConfig[]> = {
  local_disk: (t) => [
    {
      key: 'basePath',
      label: t('storageFields.basePath'),
      type: 'input',
      required: true,
      placeholder: '/data/backups',
      description: t('storageFields.baseHint'),
    },
    {
      key: 'masterRelay',
      label: t('storageFields.relay'),
      type: 'switch',
      description: t('storageFields.relayHint'),
    },
  ],
  s3: (t) => [
    {
      key: 'endpoint',
      label: 'Endpoint',
      type: 'input',
      required: true,
      placeholder: 'https://s3.amazonaws.com',
    },
    {
      key: 'region',
      label: t('storageFields.region'),
      type: 'input',
      required: true,
      placeholder: 'ap-east-1',
    },
    { key: 'bucket', label: 'Bucket', type: 'input', required: true, placeholder: 'backupx-prod' },
    {
      key: 'accessKeyId',
      label: 'Access Key ID',
      type: 'input',
      required: true,
      sensitive: true,
      placeholder: 'AKIA...',
    },
    {
      key: 'secretAccessKey',
      label: 'Secret Access Key',
      type: 'password',
      required: true,
      sensitive: true,
    },
    {
      key: 'forcePathStyle',
      label: t('storageFields.pathStyle'),
      type: 'switch',
      description: t('storageFields.pathStyleHint'),
    },
    {
      key: 'minioCapacity',
      label: t('storageFields.metrics'),
      type: 'switch',
      description: t('storageFields.metricsHint'),
    },
    {
      key: 'minioMetricsToken',
      label: t('storageFields.token'),
      type: 'password',
      sensitive: true,
      description: t('storageFields.tokenHint'),
    },
  ],
  webdav: (t) => [
    {
      key: 'endpoint',
      label: t('storageFields.webdav'),
      type: 'input',
      required: true,
      placeholder: 'https://dav.example.com/...',
    },
    { key: 'username', label: t('auth.username'), type: 'input', required: true, sensitive: true },
    {
      key: 'password',
      label: t('auth.password'),
      type: 'password',
      required: true,
      sensitive: true,
    },
    { key: 'basePath', label: t('storageFields.basePath'), type: 'input', placeholder: '/backupx' },
  ],
  google_drive: (t) => [
    { key: 'clientId', label: 'Client ID', type: 'input', required: true, sensitive: true },
    {
      key: 'clientSecret',
      label: 'Client Secret',
      type: 'password',
      required: true,
      sensitive: true,
    },
    {
      key: 'folderId',
      label: t('storageFields.folder'),
      type: 'input',
      placeholder: t('storageFields.root'),
    },
  ],
  aliyun_oss: (t) => [
    {
      key: 'region',
      label: t('storageFields.region'),
      type: 'input',
      required: true,
      placeholder: 'cn-hangzhou',
    },
    { key: 'bucket', label: 'Bucket', type: 'input', required: true },
    { key: 'accessKeyId', label: 'AccessKey ID', type: 'input', required: true, sensitive: true },
    {
      key: 'secretAccessKey',
      label: 'AccessKey Secret',
      type: 'password',
      required: true,
      sensitive: true,
    },
    { key: 'internalNetwork', label: t('storageFields.internal'), type: 'switch' },
  ],
  tencent_cos: (t) => [
    {
      key: 'region',
      label: t('storageFields.region'),
      type: 'input',
      required: true,
      placeholder: 'ap-guangzhou',
    },
    {
      key: 'bucket',
      label: 'Bucket',
      type: 'input',
      required: true,
      placeholder: 'backup-1250000000',
    },
    { key: 'accessKeyId', label: 'SecretId', type: 'input', required: true, sensitive: true },
    {
      key: 'secretAccessKey',
      label: 'SecretKey',
      type: 'password',
      required: true,
      sensitive: true,
    },
  ],
  qiniu_kodo: (t) => [
    {
      key: 'region',
      label: t('storageFields.region'),
      type: 'input',
      required: true,
      placeholder: 'z0',
    },
    { key: 'bucket', label: 'Bucket', type: 'input', required: true },
    { key: 'accessKeyId', label: 'AccessKey', type: 'input', required: true, sensitive: true },
    {
      key: 'secretAccessKey',
      label: 'SecretKey',
      type: 'password',
      required: true,
      sensitive: true,
    },
  ],
  ftp: (t) => [
    {
      key: 'host',
      label: t('storageFields.host'),
      type: 'input',
      required: true,
      placeholder: 'ftp.example.com',
    },
    { key: 'port', label: t('storageFields.port'), type: 'input', placeholder: '21' },
    { key: 'username', label: t('auth.username'), type: 'input', required: true, sensitive: true },
    {
      key: 'password',
      label: t('auth.password'),
      type: 'password',
      required: true,
      sensitive: true,
    },
    { key: 'basePath', label: t('storageFields.basePath'), type: 'input', placeholder: '/backups' },
    { key: 'useTLS', label: t('storageFields.tls'), type: 'switch' },
  ],
}

const BUILTIN_TYPES = new Set(Object.keys(BUILTIN_FIELD_CONFIG))

export function isBuiltinType(type: StorageTargetType): boolean {
  return BUILTIN_TYPES.has(type)
}

export function getStorageTargetFieldConfigs(
  type: StorageTargetType,
  t: TFunction,
): StorageTargetFieldConfig[] {
  return isBuiltinType(type) ? BUILTIN_FIELD_CONFIG[type](t) : []
}

// ---------------------------------------------------------------------------
// 存储类型完整列表（分类、中文标注、去重）
// ---------------------------------------------------------------------------

export interface TypeOption {
  label: string
  value: string
  group: string
}

// rclone 后端中不适合做存储目标的（工具类/代理类/只读类）
const EXCLUDED_BACKENDS = new Set([
  'alias',
  'cache',
  'http',
  'archive',
  'memory',
  'tardigrade', // tardigrade = storj 别名
  'union',
  'crypt',
  'chunker',
  'compress',
  'hasher',
  'combine',
  'local', // 用内置 local_disk 替代
  'drive', // 用内置 google_drive 替代（避免和 rclone 的 drive 重复）
])

// 内置类型（带中文标签的定制化类型，优先展示）
function builtinOptions(t: TFunction): TypeOption[] {
  return [
    { label: t('storage.typeLocalDisk'), value: 'local_disk', group: t('storageTypes.popular') },
    { label: t('storageTypes.s3'), value: 's3', group: t('storageTypes.popular') },
    { label: t('storageTypes.aliyun'), value: 'aliyun_oss', group: t('storageTypes.popular') },
    { label: t('storageTypes.cos'), value: 'tencent_cos', group: t('storageTypes.popular') },
    { label: t('storageTypes.kodo'), value: 'qiniu_kodo', group: t('storageTypes.popular') },
    { label: 'Google Drive', value: 'google_drive', group: t('storageTypes.popular') },
    { label: t('storageTypes.dav'), value: 'webdav', group: t('storageTypes.popular') },
    { label: 'FTP / FTPS', value: 'ftp', group: t('storageTypes.popular') },
  ]
}

// 常用后端提供本地化标注，其余沿用后端描述。
function remoteLabels(t: TFunction): Record<string, { label: string; group: string }> {
  return {
    sftp: { label: t('storageTypes.sftp'), group: t('storageTypes.transfer') },
    smb: { label: t('storageTypes.smb'), group: t('storageTypes.transfer') },
    azureblob: { label: t('storageTypes.azureBlob'), group: t('storageTypes.cloud') },
    azurefiles: { label: t('storageTypes.azureFiles'), group: t('storageTypes.cloud') },
    'google cloud storage': { label: t('storageTypes.gcs'), group: t('storageTypes.cloud') },
    b2: { label: 'Backblaze B2', group: t('storageTypes.cloud') },
    swift: { label: 'OpenStack Swift', group: t('storageTypes.cloud') },
    dropbox: { label: 'Dropbox', group: t('storageTypes.drives') },
    onedrive: { label: 'Microsoft OneDrive', group: t('storageTypes.drives') },
    box: { label: 'Box', group: t('storageTypes.drives') },
    pcloud: { label: 'pCloud', group: t('storageTypes.drives') },
    mega: { label: 'MEGA', group: t('storageTypes.drives') },
    'google photos': { label: 'Google Photos', group: t('storageTypes.drives') },
    yandex: { label: 'Yandex Disk', group: t('storageTypes.drives') },
    pikpak: { label: 'PikPak', group: t('storageTypes.drives') },
    iclouddrive: { label: 'iCloud Drive', group: t('storageTypes.drives') },
    jottacloud: { label: 'Jottacloud', group: t('storageTypes.drives') },
    hidrive: { label: 'HiDrive', group: t('storageTypes.drives') },
    protondrive: { label: 'Proton Drive', group: t('storageTypes.drives') },
    mailru: { label: 'Mail.ru Cloud', group: t('storageTypes.drives') },
    sugarsync: { label: 'SugarSync', group: t('storageTypes.drives') },
    putio: { label: 'Put.io', group: t('storageTypes.drives') },
    zoho: { label: 'Zoho WorkDrive', group: t('storageTypes.drives') },
    internxt: { label: 'Internxt Drive', group: t('storageTypes.drives') },
    seafile: { label: 'Seafile', group: t('storageTypes.hosted') },
    storj: { label: t('storageTypes.storj'), group: t('storageTypes.cloud') },
    hdfs: { label: 'Hadoop HDFS', group: t('storageTypes.enterprise') },
    oracleobjectstorage: { label: t('storageTypes.oracle'), group: t('storageTypes.cloud') },
    qingstor: { label: t('storageTypes.qingstor'), group: t('storageTypes.cloud') },
    sharefile: { label: 'Citrix ShareFile', group: t('storageTypes.enterprise') },
    filefabric: { label: 'Enterprise File Fabric', group: t('storageTypes.enterprise') },
    netstorage: { label: 'Akamai NetStorage', group: t('storageTypes.enterprise') },
    sia: { label: t('storageTypes.sia'), group: t('storageTypes.cloud') },
    koofr: { label: 'Koofr / Digi Storage', group: t('storageTypes.drives') },
    opendrive: { label: 'OpenDrive', group: t('storageTypes.drives') },
  }
}

/** 构建完整类型选项列表（内置 + rclone，去重+分类） */
export function buildAllTypeOptions(
  rcloneBackends: { name: string; description: string }[],
  t: TFunction,
): TypeOption[] {
  const result = builtinOptions(t)
  const labels = remoteLabels(t)
  const existingValues = new Set(result.map((o) => o.value))

  for (const backend of rcloneBackends) {
    if (EXCLUDED_BACKENDS.has(backend.name) || existingValues.has(backend.name)) continue
    // 也排除和内置类型实际是同一后端的（如 rclone 的 s3, ftp, webdav 已被内置覆盖）
    existingValues.add(backend.name)

    const meta = labels[backend.name]
    result.push({
      label: meta?.label ?? `${backend.name} — ${backend.description}`,
      value: backend.name,
      group: meta?.group ?? t('storageTypes.other'),
    })
  }

  return result
}

// ---------------------------------------------------------------------------
// 类型标签
// ---------------------------------------------------------------------------

const TYPE_LABELS: Record<string, string> = {
  google_drive: 'Google Drive',
  s3: 'S3 Compatible',
  webdav: 'WebDAV',
  ftp: 'FTP',
  sftp: 'SFTP',
  smb: 'SMB',
  azureblob: 'Azure Blob',
  dropbox: 'Dropbox',
  onedrive: 'OneDrive',
  b2: 'Backblaze B2',
  mega: 'MEGA',
  pcloud: 'pCloud',
  box: 'Box',
  swift: 'Swift',
  pikpak: 'PikPak',
}

export function getStorageTargetTypeLabel(type: StorageTargetType, t: TFunction = i18n.t): string {
  switch (type) {
    case 'local_disk':
      return t('storage.typeLocalDisk')
    case 'aliyun_oss':
      return t('storageTypes.aliyun')
    case 'tencent_cos':
      return t('storageTypes.cos')
    case 'qiniu_kodo':
      return t('storageTypes.kodo')
    default:
      return typeof TYPE_LABELS[type] === 'string' ? TYPE_LABELS[type] : type.toUpperCase()
  }
}

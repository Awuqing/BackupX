import i18n from '../../i18n'
import { describe, expect, it } from 'vitest'
import {
  buildAllTypeOptions,
  getStorageTargetFieldConfigs,
  getStorageTargetTypeLabel,
} from './field-config'

describe('storage target field config', () => {
  it('returns local disk field config', () => {
    const fields = getStorageTargetFieldConfigs('local_disk', i18n.t)
    expect(fields).toHaveLength(2)
    expect(getStorageTargetFieldConfigs('local_disk', i18n.getFixedT('en-US'))[0].label).toBe(
      'Base directory',
    )
    expect(fields[0]?.key).toBe('basePath')
    expect(fields[1]).toMatchObject({ key: 'masterRelay', type: 'switch' })
  })

  it('returns readable type labels', () => {
    expect(getStorageTargetTypeLabel('google_drive')).toBe('Google Drive')
    expect(getStorageTargetTypeLabel('webdav')).toBe('WebDAV')
  })
})

it('localizes storage groups, preserves backend keys and avoids duplicates', () => {
  const options = buildAllTypeOptions(
    ['s3', 'sftp', 'azureblob', 'sftp', 'other'].map((name) => ({ name, description: 'test' })),
    i18n.getFixedT('en-US'),
  )
  expect(options.filter((o) => o.value === 's3')).toHaveLength(1)
  expect(options.filter((o) => o.value === 'sftp')).toEqual([
    { value: 'sftp', label: 'SFTP (SSH file transfer)', group: 'File transfer' },
  ])
  expect(JSON.stringify(options)).not.toMatch(/\p{Script=Han}/u)
})

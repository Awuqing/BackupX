import i18n from '../../i18n'
import { describe, expect, it } from 'vitest'
import { getStorageTargetFieldConfigs, getStorageTargetTypeLabel } from './field-config'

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

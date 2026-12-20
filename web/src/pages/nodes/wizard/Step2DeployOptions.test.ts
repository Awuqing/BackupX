import { describe, expect, it } from 'vitest'
import { isAgentTag, isReleaseVersion } from './Step2DeployOptions'

describe('isReleaseVersion', () => {
  it('accepts release tags and rejects source-build versions', () => {
    expect(isReleaseVersion('v2.4.0')).toBe(true)
    expect(isReleaseVersion('2.4.0-rc.1')).toBe(true)
    expect(isReleaseVersion('dev')).toBe(false)
    expect(isReleaseVersion('00151e4')).toBe(false)
    expect(isReleaseVersion(null)).toBe(false)
    expect(isReleaseVersion('v2.6.0-714-gcb12e90')).toBe(false)
    expect(isReleaseVersion('v2.6.0-dirty')).toBe(false)
    expect(isReleaseVersion('v2.6.0-rc.2+linux')).toBe(true)
    expect(isAgentTag('v2.6.0+linux', 'docker')).toBe(false)
    expect(isAgentTag('build_2026.1', 'systemd')).toBe(true)
    expect(isAgentTag('v2.6.0/release')).toBe(false)
    expect(isAgentTag('x'.repeat(65))).toBe(false)
  })
})

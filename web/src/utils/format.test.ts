import { describe, expect, it } from 'vitest'
import { displayRate, formatBytes, formatDuration, formatPercent } from './format'

describe('format utils', () => {
  it('never rounds partial success to either extreme', () => {
    expect(displayRate(9999 / 10000)).toBe('>99.9%')
    expect(displayRate(1 / 10000)).toBe('<0.1%')
    expect(displayRate(1)).toBe('100.0%')
    expect(displayRate(null)).toBe('—')
  })

  it('formats bytes into readable units', () => {
    expect(formatBytes(0)).toBe('0 B')
    expect(formatBytes(1024)).toBe('1 KB')
    expect(formatBytes(1536)).toBe('1.5 KB')
  })

  it('keeps partial distribution shares distinct from zero and the whole', () => {
    expect(formatPercent(1 / 10000)).toBe('<0.1%')
    expect(formatPercent(1 / 1000)).toBe('0.1%')
    expect(formatPercent(995 / 1000)).toBe('99.5%')
    expect(formatPercent(999 / 1000)).toBe('99.9%')
    expect(formatPercent(9999 / 10000)).toBe('>99.9%')
    expect(formatPercent(0)).toBe('0.0%')
    expect(formatPercent(1)).toBe('100%')
    expect(formatPercent(null)).toBe('0%')
    expect(formatPercent()).toBe('0%')
  })

  it('formats percent and duration', () => {
    expect(formatPercent(0.56)).toBe('56%')
    expect(formatDuration(90061)).toBe('1 天 1 小时 1 分 1 秒')
    expect(formatDuration(86401, 'en-US')).toBe('1d 0h 0m 1s')
    expect(formatDuration(0, 'en-US')).toBe('0s')
    expect(formatDuration(45)).toBe('45 秒')
    expect(formatDuration(3661)).toBe('1 小时 1 分 1 秒')
  })
})

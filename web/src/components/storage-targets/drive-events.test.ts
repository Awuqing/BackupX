import { afterEach, expect, it, vi } from 'vitest'
import { announceDriveTarget, listenForDriveTarget } from './drive-events'

afterEach(() => vi.unstubAllGlobals())

it('sends only a target number on its own channel and releases both ends', async () => {
  const onSaved = vi.fn()
  const stop = listenForDriveTarget('flow-a', onSaved)
  expect(stop).toBeTypeOf('function')
  try {
    announceDriveTarget('flow-b', 5)
    announceDriveTarget('flow-a', 0)
    announceDriveTarget('flow-a', 1.5)
    announceDriveTarget('flow-a', 2)
    await vi.waitFor(() => expect(onSaved).toHaveBeenCalledWith(2))
    expect(onSaved).toHaveBeenCalledTimes(1)
  } finally {
    stop?.()
  }
})

it('does not turn a completed authorization into a failure if channels are blocked', () => {
  for (const Channel of [
    undefined,
    class {
      constructor() {
        throw new Error('blocked')
      }
    },
  ]) {
    vi.stubGlobal('BroadcastChannel', Channel)
    expect(listenForDriveTarget('test', vi.fn())).toBeNull()
    expect(() => announceDriveTarget('test', 7)).not.toThrow()
  }
})

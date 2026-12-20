import { afterEach, expect, it, vi } from 'vitest'
import { saveBackupArchive } from './backup-download'
import { http } from './http'

const record = { id: 17, fileName: 'data/账本 #2.db.gz', fileSize: 3, backupKind: 'full' as const }
const type = 'application/octet-stream'
const headers = { 'content-type': type, 'content-length': '3' }

function setupPicker() {
  const write = vi.fn()
  const abort = vi.fn()
  const close = vi.fn()
  const file = new WritableStream({ write, abort, close })
  const createWritable = vi.fn(async () => file)
  const picker = vi.fn(async () => ({ createWritable }))
  vi.stubGlobal('showSaveFilePicker', picker)
  return { write, close, abort, picker, createWritable }
}

function streamOf(bytes: number[]) {
  return new ReadableStream({
    start(controller) {
      for (const b of bytes) controller.enqueue(Uint8Array.of(b))
      controller.close()
    },
  })
}

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

it('streams into the chosen file without the regular API timeout and preserves the basename', async () => {
  const dest = setupPicker()
  const get = vi.spyOn(http, 'get').mockResolvedValue({ data: streamOf([1, 2, 3]), headers })
  const report = vi.fn()
  const { signal } = new AbortController()
  expect(await saveBackupArchive(record, signal, report)).toBe('saved')
  expect(dest.picker).toHaveBeenCalledWith({ suggestedName: '账本 #2.db.gz' })
  expect(get).toHaveBeenCalledWith(
    '/backup/records/17/download',
    expect.objectContaining({
      signal,
      responseType: 'stream',
      adapter: 'fetch',
      timeout: 0,
      fetchOptions: { cache: 'no-store', redirect: 'error' },
    }),
  )
  expect(dest.write.mock.calls.map(([v]) => v[0])).toEqual([1, 2, 3])
  expect(dest.close).toHaveBeenCalledOnce()
  expect(dest.abort).not.toHaveBeenCalled()
  expect(report).toHaveBeenLastCalledWith({ loaded: 3, total: 3 })
})

it.each([[1, 2], [1, 2, 3, 4], []])(
  'discards incomplete or oversized streams (%j)',
  async (...bytes: number[]) => {
    const dest = setupPicker()
    vi.spyOn(http, 'get').mockResolvedValue({ data: streamOf(bytes), headers })
    await expect(
      saveBackupArchive(record, new AbortController().signal, vi.fn()),
    ).rejects.toMatchObject({ kind: 'length' })
    expect(dest.close).not.toHaveBeenCalled()
    expect(dest.abort).toHaveBeenCalledOnce()
  },
)

it('checks CDC exports against the generated tar instead of the logical backup size', async () => {
  const dest = setupPicker()
  vi.spyOn(http, 'get').mockResolvedValue({ data: streamOf([1, 2, 3]), headers })
  expect(
    await saveBackupArchive(
      { ...record, backupKind: 'repository', fileSize: 2 },
      new AbortController().signal,
      vi.fn(),
    ),
  ).toBe('saved')
  expect(dest.picker).toHaveBeenCalledWith({ suggestedName: 'backupx-record-17.tar' })
})

it('does not start a request when the file picker is cancelled or blocked', async () => {
  const { picker } = setupPicker()
  const get = vi.spyOn(http, 'get')
  picker.mockRejectedValueOnce(new DOMException('cancel', 'AbortError'))
  expect(await saveBackupArchive(record, new AbortController().signal, vi.fn())).toBe('cancelled')
  picker.mockRejectedValueOnce(new DOMException('blocked', 'SecurityError'))
  await expect(
    saveBackupArchive(record, new AbortController().signal, vi.fn()),
  ).rejects.toMatchObject({ kind: 'picker' })
  expect(get).not.toHaveBeenCalled()
})

it('cancels incoming data and aborts the writable file on user cancellation', async () => {
  const dest = setupPicker()
  const controller = new AbortController()
  const cancel = vi.fn()
  const data = new ReadableStream({
    start(c) {
      c.enqueue(Uint8Array.of(1))
    },
    cancel,
  })
  vi.spyOn(http, 'get').mockResolvedValue({ data, headers })
  dest.write.mockImplementationOnce(() => controller.abort())
  await expect(saveBackupArchive(record, controller.signal, vi.fn())).rejects.toBeDefined()
  expect(dest.abort).toHaveBeenCalledOnce()
  expect(dest.close).not.toHaveBeenCalled()
  await vi.waitFor(() => expect(cancel).toHaveBeenCalledOnce())
})

it('cancels a non-file response before opening the destination', async () => {
  const dest = setupPicker()
  const cancel = vi.fn()
  vi.spyOn(http, 'get').mockResolvedValue({
    data: new ReadableStream({ cancel }),
    headers: { 'content-type': 'text/html' },
  })
  await expect(
    saveBackupArchive(record, new AbortController().signal, vi.fn()),
  ).rejects.toMatchObject({ kind: 'content' })
  expect(cancel).toHaveBeenCalledOnce()
  expect(dest.createWritable).not.toHaveBeenCalled()
})

it('refuses an incomplete browser download and supports explicit compatibility mode', async () => {
  const { picker } = setupPicker()
  const get = vi
    .spyOn(http, 'get')
    .mockResolvedValueOnce({ data: new Blob(['ab'], { type }), headers })
    .mockResolvedValueOnce({ data: new Blob(['abc'], { type }), headers })
  const download = vi
    .spyOn(HTMLAnchorElement.prototype, 'click')
    .mockImplementation(() => undefined)
  const objectURL = vi.fn(() => 'blob:object')
  vi.stubGlobal('URL', { createObjectURL: objectURL, revokeObjectURL: vi.fn() })
  vi.useFakeTimers()
  try {
    const { signal } = new AbortController()
    await expect(saveBackupArchive(record, signal, vi.fn(), true)).rejects.toMatchObject({
      kind: 'length',
    })
    expect(objectURL).not.toHaveBeenCalled()
    expect(await saveBackupArchive(record, signal, vi.fn(), true)).toBe('browser')
    expect(get).toHaveBeenCalledWith(
      '/backup/records/17/download',
      expect.objectContaining({ signal, responseType: 'blob', timeout: 0 }),
    )
    expect(picker).not.toHaveBeenCalled()
    expect(download).toHaveBeenCalledOnce()
    vi.advanceTimersByTime(1000)
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:object')
  } finally {
    vi.useRealTimers()
  }
})

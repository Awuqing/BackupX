import { expect, it } from 'vitest'
import { confirmTaskImport, readTaskFile, taskFileLimit } from './task-import'

function file(body: unknown) {
  return { size: 80, text: async () => JSON.stringify(body) } as File
}

it('bounds and validates files locally before sending a preview', async () => {
  await expect(readTaskFile({ size: taskFileLimit + 1 } as File)).rejects.toThrow(
    'transfer.tooLarge',
  )
  for (const input of [null, [], { tasks: [] }, { tasks: [null] }])
    await expect(readTaskFile(file(input))).rejects.toThrow('transfer.invalid')
  await expect(readTaskFile(file({ version: 'future', tasks: [{}] }))).rejects.toThrow(
    'transfer.version',
  )
  await expect(
    readTaskFile(file({ tasks: [{ extraConfig: { dbPassword: 'example' } }] })),
  ).rejects.toThrow('transfer.embedded')
  await expect(
    readTaskFile(file({ tasks: [{ name: 'files' }], pauseOnImport: false })),
  ).resolves.toEqual({ version: 'v1', tasks: [{ name: 'files' }] })
})

it('only submits reviewed tasks and matches the credential to the exact row', () => {
  const data = { version: 'v2', tasks: [{ name: ' old ' }, { name: 'broken' }, { name: ' db ' }] }
  const rows = [
    { position: 1, name: 'old', skipped: true, success: true },
    { position: 2, name: 'broken', success: false },
    { position: 3, name: 'db', success: true, needsPassword: true },
  ]
  const credentials = new Map([
    [1, 'unused'],
    [3, ' private '],
  ])
  expect(confirmTaskImport(data, rows, credentials, true)).toEqual({
    version: 'v2',
    tasks: [{ name: ' db ' }],
    pauseOnImport: true,
    databasePasswords: { db: ' private ' },
  })
  expect(() => confirmTaskImport(data, rows, new Map(), true)).toThrow('transfer.missing')
  expect(() => confirmTaskImport(data, [...rows].reverse(), credentials, true)).toThrow(
    'transfer.mismatch',
  )
})

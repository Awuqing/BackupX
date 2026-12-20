import { expect, it } from 'vitest'
import type { StorageTargetDetail } from '../../types/storage-targets'
import { connectionReview, updateStorageOption } from './storage-draft'

const target: StorageTargetDetail = {
  id: 2,
  name: 'Archive',
  type: 'webdav',
  enabled: true,
  starred: false,
  updatedAt: 'now',
  description: '',
  lastTestStatus: 'unknown',
  config: { endpoint: 'https://old.invalid', username: '********', password: '********' },
  maskedFields: ['username', 'password'],
}

it('identifies masked credentials after changing destinations and tolerates folder edits', () => {
  const review = (changes: StorageTargetDetail['config']) =>
    connectionReview(target, { ...target, config: { ...target.config, ...changes } })
  expect(review({ username: '' }).saved).toBe(true)
  expect(review({ basePath: '/another' })).toEqual({ saved: false, changed: false, pending: [] })
  expect(review({ endpoint: 'https://new.invalid' }).pending).toEqual(['username', 'password'])
  expect(review({ username: 'user' }).pending).toEqual(['password'])
  expect(review({ username: 'user', password: 'typed' }).pending).toEqual([])
})

it('never carries a new password to a different host even when creating a target', () => {
  const typed = updateStorageOption(target, 'password', ' secret ', ['password'])
  const folder = updateStorageOption(typed, 'basePath', '/new', ['password'])
  expect(folder.config.password).toBe(' secret ')
  const changed = updateStorageOption(typed, 'endpoint', 'https://other.invalid', ['password'])
  expect(changed.config.password).toBe('')
  expect(connectionReview(target, changed).pending).toContain('password')
  expect(typed.config.password).toBe(' secret ')
})

it('checks optional credentials, dynamic backends and effective FTP ports', () => {
  const s3 = {
    ...target,
    type: 's3',
    config: { bucket: 'a', minioMetricsToken: '********' },
    maskedFields: ['minioMetricsToken'],
  }
  const other = { ...s3, config: { ...s3.config, bucket: 'b' } }
  expect(connectionReview(s3, other).pending).toEqual(['minioMetricsToken'])
  expect(
    connectionReview(
      s3,
      updateStorageOption(other, 'minioMetricsToken', null, ['minioMetricsToken']),
    ).pending,
  ).toEqual([])
  const dynamic = {
    ...target,
    type: 'sftp',
    config: { root: 'a', host: '********', pass: '********' },
    maskedFields: ['host', 'pass'],
  }
  expect(
    connectionReview(dynamic, { ...dynamic, config: { ...dynamic.config, root: 'b' } }).pending,
  ).toEqual([])
  expect(
    connectionReview(dynamic, { ...dynamic, config: { ...dynamic.config, port: '2222' } }).pending,
  ).toEqual(['host', 'pass'])
  const ftp = { ...target, type: 'ftp', config: { port: 21, password: '********' } }
  expect(connectionReview(ftp, { ...ftp, config: { ...ftp.config, port: '21' } }).saved).toBe(true)
})

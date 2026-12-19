import { expect, it } from 'vitest'
import { parentDirectory, startDirectory } from './directory-path'

it('starts at the current directory or the parent of an existing database file', () => {
  expect(startDirectory('/srv/站点//', false)).toBe('/srv/站点')
  expect(startDirectory('/srv/app data/site.db', true)).toBe('/srv/app data')
  expect(startDirectory('/srv/../site', false)).toBe('/')
  expect(startDirectory('relative/path', false)).toBe('/')
  expect(parentDirectory('/srv/a\\b')).toBe('/srv')
  expect(parentDirectory('/srv')).toBe('/')
  expect(parentDirectory('/')).toBeNull()
})

it('stays on the selected Windows drive or share', () => {
  expect(startDirectory('D:/data/app.db', true)).toBe('D:\\data')
  expect(parentDirectory('D:\\data')).toBe('D:\\')
  expect(parentDirectory('D:\\')).toBeNull()
  expect(parentDirectory('\\\\host\\share\\data')).toBe('\\\\host\\share\\')
  expect(parentDirectory('\\\\host\\share\\')).toBeNull()
  expect(parentDirectory('\\data')).toBe('\\')
})

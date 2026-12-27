import { afterEach, expect, it } from 'vitest'
import { setApplicationLanguage } from '../i18n'
import { resolveErrorMessage } from './error'

afterEach(() => setApplicationLanguage('zh-CN'))
function apiError(code: string, message?: string) {
  return { isAxiosError: true, response: { data: { code, message } } }
}

it('localizes known recovery errors and preserves detailed Chinese feedback', async () => {
  const err = apiError('RESTORE_DIRECTORY_EXISTS', '请换一个未使用的目录')
  expect(resolveErrorMessage(err)).toBe('请换一个未使用的目录')
  await setApplicationLanguage('en-US')
  expect(resolveErrorMessage(err)).toBe('The destination already exists. Choose a new directory.')
  expect(resolveErrorMessage(apiError('FILE_POINT_MISMATCH'))).toContain('same node')
})

it('keeps unknown messages, plain errors and transport fallbacks usable', async () => {
  await setApplicationLanguage('en-US')
  expect(resolveErrorMessage(apiError('OTHER_FAILURE', 'Check storage'))).toBe('Check storage')
  expect(resolveErrorMessage(new Error('cancelled'))).toBe('cancelled')
  expect(resolveErrorMessage({ isAxiosError: true }, 'Retry')).toBe('Retry')
})

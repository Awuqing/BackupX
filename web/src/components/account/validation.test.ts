import { expect, it } from 'vitest'
import { accountError, newPasswordError } from './validation'

it('checks code points and the UTF-8 byte limit independently', () => {
  expect(newPasswordError('    \u3000    ')).toBe('access.invalidPassword')
  expect(newPasswordError('   ab   ')).toBe('')
  expect(newPasswordError('🗃'.repeat(7))).toBe('access.invalidPassword')
  expect(newPasswordError('🗃'.repeat(18))).toBe('')
  expect(newPasswordError('字'.repeat(24))).toBe('')
  expect(newPasswordError('字'.repeat(24) + ' ')).toBe('access.passwordBytes')
  expect(newPasswordError('a'.repeat(73))).toBe('access.passwordBytes')
})

it('checks the trimmed username and display name like the initial administrator API', () => {
  expect(accountError('  abc  ', '🗃'.repeat(128))).toBe('')
  expect(accountError('  🗃a ', 'Team')).toBe('access.invalidName')
  expect(accountError('x'.repeat(65), 'Team')).toBe('access.invalidName')
  expect(accountError('abc', '  ')).toBe('access.invalidDisplay')
  expect(accountError('abc', 'x'.repeat(129))).toBe('access.invalidDisplay')
})

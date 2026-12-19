import { afterEach, expect, it, vi } from 'vitest'
import {
  beginWebAuthnRegistration,
  configureOtp,
  finishWebAuthnRegistration,
} from '../../services/auth'
import { createWebAuthnCredential } from '../../utils/webauthn'
import { runSecurityAction } from './securityActions'

vi.mock('../../services/auth', () => ({
  beginWebAuthnRegistration: vi.fn(),
  finishWebAuthnRegistration: vi.fn(),
  configureOtp: vi.fn(),
}))
vi.mock('../../utils/webauthn', () => ({ createWebAuthnCredential: vi.fn() }))
afterEach(() => vi.resetAllMocks())

it('only submits the chosen contact when enabling, and no contact when disabling', async () => {
  const password = ' pass word '
  await runSecurityAction(
    { type: 'otp', channel: 'email', enabled: true, contact: ' user@example.com ' },
    password,
    '',
    () => true,
  )
  await runSecurityAction(
    { type: 'otp', channel: 'sms', enabled: false, contact: 'unsaved number' },
    password,
    '',
    () => true,
  )
  expect(vi.mocked(configureOtp).mock.calls).toEqual([
    [{ currentPassword: password, channel: 'email', enabled: true, email: 'user@example.com' }],
    [{ currentPassword: password, channel: 'sms', enabled: false }],
  ])
})

it('stops registration before or during the native prompt if the original session ends', async () => {
  await runSecurityAction({ type: 'register' }, 'test password', '', () => false)
  expect(createWebAuthnCredential).not.toHaveBeenCalled()
  const active = vi.fn().mockReturnValueOnce(true).mockReturnValue(false)
  await runSecurityAction({ type: 'register' }, 'test password', '', active)
  expect(beginWebAuthnRegistration).toHaveBeenCalledTimes(2)
  expect(createWebAuthnCredential).toHaveBeenCalledOnce()
  expect(finishWebAuthnRegistration).not.toHaveBeenCalled()
})

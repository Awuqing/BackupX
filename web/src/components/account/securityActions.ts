import {
  beginWebAuthnRegistration,
  configureOtp,
  deleteWebAuthnCredential,
  disableTwoFactor,
  enableTwoFactor,
  finishWebAuthnRegistration,
  prepareTwoFactor,
  regenerateRecoveryCodes,
  revokeTrustedDevice,
  type OTPChannel,
  type TwoFactorSetupResult,
  type UserInfo,
} from '../../services/auth'
import { createWebAuthnCredential } from '../../utils/webauthn'

export type SecurityAction =
  | { type: 'prepare' | 'enable' | 'regenerate' | 'disable' | 'register' }
  | { type: 'deleteKey'; id: string }
  | { type: 'revoke'; id: string; remaining: number }
  | { type: 'otp'; channel: OTPChannel; enabled: boolean; contact: string }

export interface SecurityControls {
  disabled: boolean
  request: (action: SecurityAction, confirmation?: string) => void
}

interface SecurityResult {
  setup?: TwoFactorSetupResult
  user?: UserInfo
  recoveryCodes?: string[]
  trustedDeviceCount?: number
}

export async function runSecurityAction(
  action: SecurityAction,
  currentPassword: string,
  code: string,
  active: () => boolean,
): Promise<SecurityResult> {
  switch (action.type) {
    case 'prepare':
      return { setup: await prepareTwoFactor({ currentPassword }) }
    case 'enable':
      return enableTwoFactor({ code })
    case 'regenerate':
      return regenerateRecoveryCodes({ currentPassword, code })
    case 'disable':
      return { user: await disableTwoFactor({ currentPassword, code }) }
    case 'register': {
      const options = await beginWebAuthnRegistration({ currentPassword })
      if (!active()) return {}
      const credential = await createWebAuthnCredential(options)
      // 浏览器原生验证期间，登录可能已经过期或切换到另一账户。
      if (!active()) return {}
      return {
        user: await finishWebAuthnRegistration({
          name: navigator.userAgent.slice(0, 120),
          credential,
        }),
      }
    }
    case 'deleteKey':
      return { user: await deleteWebAuthnCredential(action.id, { currentPassword }) }
    case 'revoke':
      await revokeTrustedDevice(action.id, { currentPassword })
      return { trustedDeviceCount: action.remaining }
    case 'otp': {
      const { channel, enabled, contact } = action
      const address = channel === 'email' ? { email: contact.trim() } : { phone: contact.trim() }
      return {
        user: await configureOtp({
          currentPassword,
          channel,
          enabled,
          ...(enabled ? address : {}),
        }),
      }
    }
  }
}

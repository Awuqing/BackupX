import { http, type ApiEnvelope, unwrapApiEnvelope } from './http'

export type UserRole = 'admin' | 'operator' | 'viewer'

export interface UserSummary {
  id: number
  username: string
  displayName: string
  email: string
  phone: string
  role: UserRole
  disabled: boolean
  mfaEnabled: boolean
  twoFactorEnabled: boolean
  twoFactorRecoveryCodesRemaining: number
  webAuthnEnabled: boolean
  webAuthnCredentialCount: number
  trustedDeviceCount: number
  emailOtpEnabled: boolean
  smsOtpEnabled: boolean
  createdAt: string
}

export interface UserUpsertPayload {
  username: string
  password?: string
  displayName: string
  email?: string
  phone?: string
  role: UserRole
  disabled: boolean
}

export async function listUsers(signal?: AbortSignal) {
  const response = await http.get<ApiEnvelope<UserSummary[]>>('/users', { signal })
  return unwrapApiEnvelope(response.data)
}

export async function createUser(payload: UserUpsertPayload) {
  const response = await http.post<ApiEnvelope<UserSummary>>('/users', payload)
  return unwrapApiEnvelope(response.data)
}

export async function updateUser(id: number, payload: UserUpsertPayload) {
  const response = await http.put<ApiEnvelope<UserSummary>>(`/users/${id}`, payload)
  return unwrapApiEnvelope(response.data)
}

export async function deleteUser(id: number) {
  const response = await http.delete<ApiEnvelope<{ deleted: boolean }>>(`/users/${id}`)
  return unwrapApiEnvelope(response.data)
}

export async function resetUserTwoFactor(id: number) {
  const response = await http.post<ApiEnvelope<UserSummary>>(`/users/${id}/2fa/reset`)
  return unwrapApiEnvelope(response.data)
}

export async function revokeUserSessions(id: number) {
  const response = await http.post<ApiEnvelope<UserSummary>>(`/users/${id}/revoke-sessions`)
  return unwrapApiEnvelope(response.data)
}

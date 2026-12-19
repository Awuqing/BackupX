export type NotificationType = 'email' | 'webhook' | 'telegram'
export type NotificationFieldType = 'input' | 'password' | 'number' | 'textarea'

export interface NotificationSummary {
  id: number
  loginOtp?: boolean
  name: string
  type: NotificationType
  enabled: boolean
  onSuccess: boolean
  onFailure: boolean
  eventTypes?: string[] | null
  updatedAt: string
}

export interface LoginDeliveryChange {
  enabled: boolean
  previousId: number
  expectedUpdatedAt: string
  endpoint?: string
}

export interface NotificationDetail extends NotificationSummary {
  config: Record<string, string | number>
  maskedFields?: string[]
}

export interface NotificationPayload {
  name: string
  type: NotificationType
  enabled: boolean
  onSuccess: boolean
  onFailure: boolean
  eventTypes?: string[]
  config: Record<string, string | number | null>
}

export interface NotificationFieldConfig {
  key: string
  label: string
  type: NotificationFieldType
  required?: boolean
  placeholder?: string
  description?: string
  sensitive?: boolean
}

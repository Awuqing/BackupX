import { Select } from '@arco-design/web-react'
import type { CSSProperties } from 'react'
import { useTranslation } from 'react-i18next'
import type { UserRole } from '../../services/users'

interface AdminRoleSelectProps {
  value: UserRole
  onChange: (role: UserRole) => void
  disabled?: boolean
  style?: CSSProperties
}

export function AdminRoleSelect({ value, onChange, disabled, style }: AdminRoleSelectProps) {
  const { t } = useTranslation()
  return (
    <Select
      aria-label={t('access.role')}
      value={value}
      options={(['admin', 'operator', 'viewer'] as const).map((value) => ({
        value,
        label: t(value === 'admin' ? 'menu.administrator' : 'menu.' + value),
      }))}
      disabled={disabled}
      style={style}
      onChange={(role) => onChange(role as UserRole)}
    />
  )
}

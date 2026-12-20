import { Avatar, Button, Dropdown, Menu } from '@arco-design/web-react'
import { useEffect, useState } from 'react'
import { IconDown, IconLanguage, IconLock, IconPoweroff, IconSafe } from '../icons'
import { normalizeLanguage, setApplicationLanguage } from '../../i18n'
import type { UserInfo } from '../../services/auth'
import { useAuthStore } from '../../stores/auth'
import { useTranslation } from 'react-i18next'
import { ChangePasswordModal } from './ChangePasswordModal'
import { MfaSettingsModal } from './MfaSettingsModal'

interface AccountControlsProps {
  user: UserInfo | null
}

export function AccountControls({ user }: AccountControlsProps) {
  const { t, i18n } = useTranslation()
  const nextLanguage = normalizeLanguage(i18n.resolvedLanguage) === 'zh-CN' ? 'en-US' : 'zh-CN'
  const name = user?.displayName || user?.username || t('menu.account')
  const role = user?.role === 'admin' ? 'administrator' : user?.role
  const [passwordVisible, setPasswordVisible] = useState(false)
  const [securityVisible, setSecurityVisible] = useState(false)
  const logout = useAuthStore((state) => state.logout)
  useEffect(
    () =>
      useAuthStore.subscribe((state, previous) => {
        if (state.token !== previous.token || state.user?.id !== previous.user?.id) {
          setPasswordVisible(false)
          setSecurityVisible(false)
        }
      }),
    [],
  )

  const droplist = (
    <Menu
      onClickMenuItem={(key) => {
        if (key === 'password') {
          setPasswordVisible(true)
        } else if (key === 'two-factor') {
          setSecurityVisible(true)
        } else if (key === 'language') {
          void setApplicationLanguage(nextLanguage)
        } else if (key === 'logout') {
          logout()
        }
      }}
    >
      <Menu.Item key="password">
        <IconLock style={{ marginRight: 8 }} />
        {t('auth.changePassword')}
      </Menu.Item>
      <Menu.Item key="two-factor">
        <IconSafe style={{ marginRight: 8 }} />
        {t('menu.security')}
      </Menu.Item>
      <Menu.Item key="language">
        <IconLanguage style={{ marginRight: 8 }} />
        <span lang={nextLanguage}>{nextLanguage === 'en-US' ? 'English' : '简体中文'}</span>
      </Menu.Item>
      <Menu.Item key="logout">
        <IconPoweroff style={{ marginRight: 8 }} />
        {t('auth.logout')}
      </Menu.Item>
    </Menu>
  )

  return (
    <>
      <Dropdown droplist={droplist} position="br" trigger="click">
        <Button
          type="text"
          aria-label={t('menu.account') + ' · ' + name}
          style={{ display: 'flex', alignItems: 'center', gap: 6 }}
        >
          <Avatar size={28} style={{ backgroundColor: 'var(--color-primary-6)' }}>
            {Array.from(name)[0]}
          </Avatar>
          <span className="bx-account-name">{name}</span>
          <span className="bx-role" style={{ color: 'var(--bx-muted)', fontSize: 12 }}>
            {role && t('menu.' + role, role)}
          </span>
          <IconDown />
        </Button>
      </Dropdown>

      {passwordVisible ? (
        <ChangePasswordModal username={user?.username} onClose={() => setPasswordVisible(false)} />
      ) : null}
      {securityVisible && user ? (
        <MfaSettingsModal user={user} onClose={() => setSecurityVisible(false)} />
      ) : null}
    </>
  )
}

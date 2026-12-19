import { Alert, Button } from '@arco-design/web-react'
import { useTranslation } from 'react-i18next'
import { PageHeading } from '../../components/common/PageHeading'
import '../../components/common/edit-drawer.css'
import { Outlet, useLocation, useNavigate } from 'react-router-dom'
import { IconCommand, IconList, IconUser } from '../../components/icons'
import { useAuthStore } from '../../stores/auth'
import { isAdmin } from '../../utils/permissions'
import './admin.css'

const sections = [
  { path: '/admin/users', label: 'access.accounts', icon: <IconUser /> },
  { path: '/admin/api-keys', label: 'access.keys', icon: <IconCommand /> },
]

export function AdminLayout() {
  const { t } = useTranslation()
  const user = useAuthStore((state) => state.user)
  const location = useLocation()
  const navigate = useNavigate()

  if (!isAdmin(user)) {
    return <Alert type="warning" content={t('access.denied')} />
  }

  return (
    <div className="bx-page admin-page">
      <PageHeading title={t('menu.admin')} description={t('access.intro')}>
        <Button
          icon={<IconList />}
          onClick={() =>
            navigate(
              '/audit?category=' + (location.pathname.includes('api-keys') ? 'api_key' : 'user'),
            )
          }
        >
          {t('access.audit')}
        </Button>
      </PageHeading>

      <nav className="admin-page__nav" aria-label={t('access.sections')}>
        {sections.map((section) => {
          const selected = location.pathname.startsWith(section.path)
          return (
            <Button
              key={section.path}
              type={selected ? 'outline' : 'text'}
              icon={section.icon}
              aria-current={selected ? 'page' : undefined}
              onClick={() => navigate(section.path)}
            >
              {t(section.label)}
            </Button>
          )
        })}
      </nav>

      <Outlet />
    </div>
  )
}

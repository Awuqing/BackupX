import { Button, Drawer } from '@arco-design/web-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, Outlet, useLocation } from 'react-router-dom'
import { AccountControls } from '../components/account/AccountControls'
import { EventCenter } from '../components/common/EventCenter'
import { GlobalSearch } from '../components/common/GlobalSearch'
import { IconCloud, IconMenuFold, IconMenuUnfold } from '../components/icons'
import { appMenuItems, menuGroups, resolveSelectedMenuKey } from '../router/routes'
import { useAuthStore } from '../stores/auth'
import { isAdmin } from '../utils/permissions'
import '../components/common/console.css'
import './app-layout.css'

const compactQuery = '(max-width: 900px)'

export function AppLayout() {
  const { t } = useTranslation()
  const [collapsed, setCollapsed] = useState(false)
  const [compact, setCompact] = useState(() => window.matchMedia(compactQuery).matches)
  const [drawerOpen, setDrawerOpen] = useState(false)
  const { pathname } = useLocation()
  const user = useAuthStore((state) => state.user)
  const content = useRef<HTMLElement>(null)
  const selected = resolveSelectedMenuKey(pathname)
  const expanded = compact ? drawerOpen : !collapsed
  const items = appMenuItems.filter((item) => !item.adminOnly || isAdmin(user))

  useEffect(() => {
    const media = window.matchMedia(compactQuery)
    const update = () => {
      setCompact(media.matches)
      setDrawerOpen(false)
    }
    media.addEventListener('change', update)
    return () => media.removeEventListener('change', update)
  }, [])

  useEffect(() => {
    setDrawerOpen(false)
    if (content.current) content.current.scrollTop = 0
  }, [pathname])

  const navigation = (
    <nav aria-label={t('menu.navigation')} className="bx-nav">
      {menuGroups.map((group) => (
        <div className="bx-nav-group" key={group}>
          {expanded && <div className="bx-nav-heading">{t('menu.' + group)}</div>}
          {items
            .filter((item) => item.group === group)
            .map((item) => {
              const label = t('menu.' + item.labelKey)
              return (
                <Link
                  key={item.key}
                  to={item.key}
                  aria-label={label}
                  title={expanded ? undefined : label}
                  aria-current={selected === item.key ? 'page' : undefined}
                  onClick={() => setDrawerOpen(false)}
                >
                  {item.icon}
                  {expanded && label}
                </Link>
              )
            })}
        </div>
      ))}
    </nav>
  )

  return (
    <div className="bx-app">
      <a href="#bx-content" className="bx-skip">
        {t('menu.skip')}
      </a>
      {compact ? (
        <Drawer
          visible={drawerOpen}
          placement="left"
          width="min(284px, 90vw)"
          title="BackupX"
          footer={null}
          bodyStyle={{ padding: 0, background: 'var(--bx-navy)' }}
          unmountOnExit
          onCancel={() => setDrawerOpen(false)}
        >
          {navigation}
        </Drawer>
      ) : (
        <aside className="bx-sidebar" data-collapsed={collapsed}>
          <Link className="bx-brand" to="/dashboard" aria-label="BackupX">
            <span>
              <IconCloud />
            </span>
            {!collapsed && 'BackupX'}
          </Link>
          {navigation}
        </aside>
      )}

      <div className="bx-workspace">
        <header className="bx-topbar">
          <Button
            type="text"
            aria-label={t(expanded ? 'menu.collapse' : 'menu.expand')}
            aria-expanded={expanded}
            icon={expanded ? <IconMenuFold /> : <IconMenuUnfold />}
            onClick={() => (compact ? setDrawerOpen(!drawerOpen) : setCollapsed(!collapsed))}
          />
          {compact && (
            <Link className="bx-topbar-brand" to="/dashboard">
              BackupX
            </Link>
          )}
          <GlobalSearch />
          <div className="bx-account">
            <EventCenter />
            <AccountControls user={user} />
          </div>
        </header>
        <main id="bx-content" tabIndex={-1} ref={content} className="bx-content">
          <Outlet />
        </main>
      </div>
    </div>
  )
}

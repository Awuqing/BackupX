import { lazy, type ReactElement, type ReactNode } from 'react'
import { Navigate } from 'react-router-dom'
import {
  IconBook,
  IconCalendarClock,
  IconCopy,
  IconDashboard,
  IconDesktop,
  IconFile,
  IconFilePdf,
  IconFolder,
  IconHistory,
  IconList,
  IconNotification,
  IconRefresh,
  IconSafe,
  IconSettings,
  IconStorage,
  IconUser,
} from '../components/icons'

const AdminLayout = lazy(() =>
  import('../pages/admin/AdminLayout').then((module) => ({ default: module.AdminLayout })),
)
const ApiKeysPage = lazy(() =>
  import('../pages/admin/ApiKeysPage').then((module) => ({ default: module.ApiKeysPage })),
)
const UsersPage = lazy(() =>
  import('../pages/admin/UsersPage').then((module) => ({ default: module.UsersPage })),
)
const AuditLogsPage = lazy(() =>
  import('../pages/audit/AuditLogsPage').then((module) => ({ default: module.AuditLogsPage })),
)
const FileRecoveryPage = lazy(() => import('../pages/file-recovery/FileRecoveryPage'))
const BackupRecordsPage = lazy(() =>
  import('../pages/backup-records/BackupRecordsPage').then((module) => ({
    default: module.BackupRecordsPage,
  })),
)
const BackupTasksPage = lazy(() =>
  import('../pages/backup-tasks/BackupTasksPage').then((module) => ({
    default: module.BackupTasksPage,
  })),
)
const DashboardPage = lazy(() =>
  import('../pages/dashboard/DashboardPage').then((module) => ({ default: module.DashboardPage })),
)
const NodesPage = lazy(() => import('../pages/nodes/NodesPage'))
const NotificationsPage = lazy(() =>
  import('../pages/notifications/NotificationsPage').then((module) => ({
    default: module.NotificationsPage,
  })),
)
const ReplicationRecordsPage = lazy(() =>
  import('../pages/replication-records/ReplicationRecordsPage').then((module) => ({
    default: module.ReplicationRecordsPage,
  })),
)
const ScheduleCalendarPage = lazy(() => import('../pages/schedule-calendar/ScheduleCalendarPage'))
const ReportsPage = lazy(() =>
  import('../pages/reports/ReportsPage').then((module) => ({ default: module.ReportsPage })),
)
const RestoreRecordsPage = lazy(() =>
  import('../pages/restore-records/RestoreRecordsPage').then((module) => ({
    default: module.RestoreRecordsPage,
  })),
)
const SettingsPage = lazy(() =>
  import('../pages/settings/SettingsPage').then((module) => ({ default: module.SettingsPage })),
)
const StorageTargetsPage = lazy(() =>
  import('../pages/storage-targets/StorageTargetsPage').then((module) => ({
    default: module.StorageTargetsPage,
  })),
)
const TaskTemplatesPage = lazy(() =>
  import('../pages/task-templates/TaskTemplatesPage').then((module) => ({
    default: module.TaskTemplatesPage,
  })),
)
const VerificationRecordsPage = lazy(() =>
  import('../pages/verification-records/VerificationRecordsPage').then((module) => ({
    default: module.VerificationRecordsPage,
  })),
)

export const menuGroups = ['overview', 'protection', 'resources', 'management'] as const

interface MenuMetadata {
  group: (typeof menuGroups)[number]
  labelKey: string
  icon: ReactNode
  adminOnly?: boolean
  matchAliases?: readonly string[]
}

export interface AppRouteDefinition {
  path: string
  element: ReactElement
  indexRedirect?: string
  children?: readonly AppRouteDefinition[]
  menu?: MenuMetadata
}

export const appRoutes: readonly AppRouteDefinition[] = [
  {
    path: 'dashboard',
    element: <DashboardPage />,
    menu: { group: 'overview', labelKey: 'dashboard', icon: <IconDashboard /> },
  },
  {
    path: 'backup/calendar',
    element: <ScheduleCalendarPage />,
    menu: { group: 'overview', labelKey: 'scheduleCalendar', icon: <IconCalendarClock /> },
  },
  {
    path: 'reports',
    element: <ReportsPage />,
    menu: { group: 'overview', labelKey: 'reports', icon: <IconFilePdf /> },
  },
  {
    path: 'backup/tasks',
    element: <BackupTasksPage />,
    menu: { group: 'protection', labelKey: 'backupTasks', icon: <IconFile /> },
  },
  {
    path: 'backup/records',
    element: <BackupRecordsPage />,
    menu: { group: 'protection', labelKey: 'backupRecords', icon: <IconHistory /> },
  },
  {
    path: 'restore/files',
    element: <FileRecoveryPage />,
    menu: { group: 'protection', labelKey: 'fileRecovery', icon: <IconFolder /> },
  },
  {
    path: 'restore/records',
    element: <RestoreRecordsPage />,
    menu: { group: 'protection', labelKey: 'restoreRecords', icon: <IconRefresh /> },
  },
  {
    path: 'verify/records',
    element: <VerificationRecordsPage />,
    menu: { group: 'protection', labelKey: 'verification', icon: <IconSafe /> },
  },
  {
    path: 'replication/records',
    element: <ReplicationRecordsPage />,
    menu: { group: 'protection', labelKey: 'replication', icon: <IconCopy /> },
  },
  {
    path: 'task-templates',
    element: <TaskTemplatesPage />,
    menu: { group: 'protection', labelKey: 'templates', icon: <IconBook /> },
  },
  {
    path: 'storage-targets',
    element: <StorageTargetsPage />,
    menu: { group: 'resources', labelKey: 'storageTargets', icon: <IconStorage /> },
  },
  {
    path: 'nodes',
    element: <NodesPage />,
    menu: { group: 'resources', labelKey: 'nodes', icon: <IconDesktop /> },
  },
  {
    path: 'settings/notifications',
    element: <NotificationsPage />,
    menu: { group: 'management', labelKey: 'notifications', icon: <IconNotification /> },
  },
  {
    path: 'admin',
    element: <AdminLayout />,
    indexRedirect: 'users',
    menu: { group: 'management', labelKey: 'admin', icon: <IconUser />, adminOnly: true },
    children: [
      { path: 'users', element: <UsersPage /> },
      { path: 'api-keys', element: <ApiKeysPage /> },
    ],
  },
  {
    path: 'audit',
    element: <AuditLogsPage />,
    menu: { group: 'management', labelKey: 'audit', icon: <IconList /> },
  },
  {
    path: 'settings',
    element: <SettingsPage />,
    menu: {
      group: 'management',
      labelKey: 'settings',
      icon: <IconSettings />,
      matchAliases: ['/system-info'],
    },
  },
  {
    path: 'system-info',
    element: <Navigate to="/settings" replace />,
  },
]

export interface AppMenuItem extends MenuMetadata {
  key: string
}

function absolutePath(path: string) {
  return `/${path.replace(/^\/+/, '')}`
}

export const appMenuItems: readonly AppMenuItem[] = appRoutes.flatMap((route) =>
  route.menu ? [{ key: absolutePath(route.path), ...route.menu }] : [],
)

function matchesMenuItem(pathname: string, item: AppMenuItem) {
  const prefixes = [item.key, ...(item.matchAliases ?? [])]
  return prefixes.some((prefix) => pathname === prefix || pathname.startsWith(`${prefix}/`))
}

export function resolveSelectedMenuKey(pathname: string) {
  const match = appMenuItems
    .filter((item) => matchesMenuItem(pathname, item))
    .sort((left, right) => right.key.length - left.key.length)[0]
  return match?.key ?? pathname
}

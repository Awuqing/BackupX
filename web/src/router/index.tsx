import { lazy } from 'react'
import { Navigate, Route, Routes } from 'react-router-dom'
import { DeferredContent } from '../components/common/DeferredContent'
import { LoginPage } from '../pages/login/LoginPage'
import { ProtectedRoute } from './ProtectedRoute'
import { appRoutes, type AppRouteDefinition } from './routes'

const GoogleDriveCallbackPage = lazy(() =>
  import('../pages/storage-targets/GoogleDriveCallbackPage').then((module) => ({
    default: module.GoogleDriveCallbackPage,
  })),
)

const AppLayout = lazy(() =>
  import('../layouts/AppLayout').then((module) => ({ default: module.AppLayout })),
)

function renderRoute(route: AppRouteDefinition) {
  return (
    <Route
      key={route.path}
      path={route.path}
      element={<DeferredContent key={route.path}>{route.element}</DeferredContent>}
    >
      {route.indexRedirect ? (
        <Route index element={<Navigate to={route.indexRedirect} replace />} />
      ) : null}
      {route.children?.map(renderRoute)}
    </Route>
  )
}

export function RouterView() {
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      {/* 回调页自行检查登录状态，避免把授权参数写入登录后的返回地址。 */}
      <Route
        path="/storage-targets/google-drive/callback"
        element={
          <DeferredContent>
            <GoogleDriveCallbackPage />
          </DeferredContent>
        }
      />
      <Route
        path="/"
        element={
          <ProtectedRoute>
            <DeferredContent>
              <AppLayout />
            </DeferredContent>
          </ProtectedRoute>
        }
      >
        <Route index element={<Navigate to="/dashboard" replace />} />
        {appRoutes.map(renderRoute)}
      </Route>
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  )
}

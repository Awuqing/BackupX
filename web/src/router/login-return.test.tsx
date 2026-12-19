import { act, cleanup, render, screen } from '@testing-library/react'
import { MemoryRouter, Routes, Route, useLocation } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import '../i18n'
import { LoginPage } from '../pages/login/LoginPage'
import { ProtectedRoute } from './ProtectedRoute'
import { useAuthStore } from '../stores/auth'

vi.mock('../services/auth', () => ({ fetchSetupStatus: async () => ({ initialized: true }) }))

function Target() {
  const { pathname, search, hash } = useLocation()
  return <div>{pathname + search + hash}</div>
}
function renderPage(entry: string | { pathname: string; state: { from: string } }) {
  render(
    <MemoryRouter initialEntries={[entry]}>
      <Routes>
        <Route path="/login" element={<LoginPage />} />
        <Route
          path="*"
          element={
            <ProtectedRoute>
              <Target />
            </ProtectedRoute>
          }
        />
      </Routes>
    </MemoryRouter>,
  )
}
beforeEach(() => {
  useAuthStore.setState({ token: '', user: null, status: 'anonymous', bootstrapped: true })
})
afterEach(cleanup)

it('restores the selected backup, filters and page after reauthentication', async () => {
  const original = '/backup/records?taskId=5&recordId=42&page=2&q=db%20files#logs'
  renderPage(original)
  await screen.findByPlaceholderText(/用户名/)
  act(() => useAuthStore.setState({ status: 'authenticated' }))
  expect(await screen.findByText(original)).toBeInTheDocument()
})

it.each([
  'https://example.invalid/',
  '//example.invalid',
  '/\\example.invalid',
  '/login?next=/',
  '/../login',
])('ignores an invalid return location %s', async (from) => {
  useAuthStore.setState({ status: 'authenticated' })
  renderPage({ pathname: '/login', state: { from } })
  expect(await screen.findByText('/dashboard')).toBeInTheDocument()
})

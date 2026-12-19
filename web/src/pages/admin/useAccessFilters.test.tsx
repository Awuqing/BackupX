import { act, renderHook } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { expect, it } from 'vitest'
import { useAccessFilters } from './useAccessFilters'

it('keeps searches out of shared URLs, resets older pages and never accepts unknown views', () => {
  const items = Array.from({ length: 21 }, (_, index) => ({
    id: index + 1,
    role: 'viewer' as const,
    email: index + '@example.invalid',
  }))
  const { result } = renderHook(
    () => ({
      location: useLocation(),
      ...useAccessFilters(items, {
        idField: 'userId',
        values: (row) => [row.email],
        views: { active: (row) => row.id < 11 },
      }),
    }),
    {
      wrapper: ({ children }) => (
        <MemoryRouter
          useTransitions={false}
          initialEntries={['/admin/users?page=3&view=constructor']}
        >
          {children}
        </MemoryRouter>
      ),
    },
  )
  expect(result.current.pageItems).toHaveLength(1)
  act(() => result.current.filter.onSearch('13@example.invalid'))
  expect(result.current.pageItems[0].id).toBe(14)
  expect(result.current.location.search).not.toMatch(/page=|13|example/)
  act(() => result.current.select('active', 'viewer'))
  expect(result.current.pageItems).toHaveLength(10)
  expect(result.current.location.search).toContain('view=active')
  act(() => result.current.filter.reset())
  expect(result.current.pagination.result.total).toBe(21)
})

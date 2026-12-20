import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, it } from 'vitest'
import '../../i18n'
import { WindowTimeline } from './WindowTimeline'

afterEach(cleanup)

it('shows both parts of an overnight window on the actual selected day', () => {
  const { rerender } = render(<WindowTimeline slot={{ days: [6], start: '22:00', end: '06:00' }} />)
  expect(screen.getByText('周六')).toBeVisible()
  expect(screen.getByText('00:00–06:00、22:00–24:00')).toBeVisible()
  expect(screen.queryByText('周日')).toBeNull()
  rerender(<WindowTimeline slot={{ days: [6, 0], start: '22:00', end: '00:00' }} />)
  expect(screen.getByText('周六、周日')).toBeVisible()
  expect(screen.getByText('22:00–24:00')).toBeVisible()
})

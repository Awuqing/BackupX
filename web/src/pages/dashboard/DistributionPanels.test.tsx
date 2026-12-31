import { cleanup, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, expect, it } from 'vitest'
import '../../i18n'
import { DistributionPanels } from './DistributionPanels'

afterEach(cleanup)

it.each([
  [9999, 1, '>99.9%', '<0.1%'],
  [0, 0, '0.0%', '0.0%'],
])('shows the storage shares for %i and %i bytes', (a, b, shareA, shareB) => {
  const usage = [
    { storageTargetId: 1, targetName: 'cold', totalSize: a },
    { storageTargetId: 2, targetName: 'warm', totalSize: b },
  ]
  render(
    <MemoryRouter>
      <DistributionPanels usage={usage} statsFailed={false} tasksFailed={false} />
    </MemoryRouter>,
  )
  expect(screen.getByRole('link', { name: /^cold / })).toHaveTextContent(shareA)
  expect(screen.getByRole('link', { name: /^warm / })).toHaveTextContent(shareB)
})

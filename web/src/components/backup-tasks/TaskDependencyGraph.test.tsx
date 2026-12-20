import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import '../../i18n'
import type { BackupTaskSummary } from '../../types/backup-tasks'
import { TaskDependencyGraph } from './TaskDependencyGraph'
import { dependencyLayout } from './dependency-layout'

vi.mock('echarts-for-react/lib/core', () => ({ default: () => null }))
afterEach(cleanup)

it('keeps parents left of their children across reordered and partially cyclic data', () => {
  const edges = [
    { source: '1', target: '3' },
    { source: '2', target: '3' },
    { source: '1', target: '2' },
  ]
  const ordered = dependencyLayout(edges)
  expect(ordered.map((n) => n.id)).toEqual(['1', '2', '3'])
  expect(ordered[0].x).toBeLessThan(ordered[1].x)
  expect(ordered[1].x).toBeLessThan(ordered[2].x)
  expect(dependencyLayout([...edges].reverse())).toEqual(ordered)
  const cycle = dependencyLayout([...edges, { source: '3', target: '2' }])
  expect(cycle.map((n) => n.id)).toEqual(['1', '2', '3'])
})

it('lists each dependency once, shows unavailable tasks and opens either end from the keyboard list', () => {
  const tasks = [
    { id: 1, name: '库', lastStatus: 'success', enabled: true },
    { id: 2, name: '归档', lastStatus: 'failed', enabled: false, dependsOnTaskIds: [1, 1, 3] },
    { id: 4, name: '未关联' },
  ] as BackupTaskSummary[]
  const select = vi.fn()
  render(<TaskDependencyGraph tasks={tasks} onSelect={select} />)
  const rows = screen.getAllByRole('listitem')
  expect(rows).toHaveLength(2)
  expect(rows[0]).toHaveTextContent('已禁用')
  expect(rows[1]).toHaveTextContent('未找到任务 #3')
  expect(screen.queryByText('未关联')).not.toBeInTheDocument()
  fireEvent.click(within(rows[0]).getByRole('button', { name: '库' }))
  fireEvent.click(within(rows[0]).getByRole('button', { name: '归档' }))
  expect(select.mock.calls).toEqual([[1], [2]])
})

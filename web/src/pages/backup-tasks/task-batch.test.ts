import { expect, it } from 'vitest'
import { taskBatchRows } from './task-batch'

it('keeps the submitted order and correlates only exact task IDs with records', () => {
  const rows = taskBatchRows(
    [7, 8, 9],
    [{ id: 7, name: '站点' }],
    [
      { id: 8, name: '订单', success: false, error: 'busy' },
      { id: 18, success: true, recordId: 41 },
      { id: 7, success: true, recordId: 17 },
    ],
  )
  expect(rows).toEqual([
    { id: 7, name: '站点', state: 'accepted', recordId: 17 },
    { id: 8, name: '订单', state: 'rejected', error: 'busy' },
    { id: 9, name: '', state: 'unknown' },
  ])
})

it('does not retry ambiguous results or link to invalid records', () => {
  const rows = taskBatchRows(
    [1, 2, 3],
    [],
    [
      { id: 1, success: true },
      { id: 1, success: false },
      { id: 2, success: false, unconfirmed: true },
      { id: 3, success: true, recordId: -1 },
    ],
  )
  expect(rows.map((row) => row.state)).toEqual(['unknown', 'unknown', 'accepted'])
  expect(rows[2].recordId).toBeUndefined()
})

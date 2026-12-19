import { describe, expect, it } from 'vitest'
import { changeRecordFilter, recordPageQuery } from './record-filters'

describe('record page filters', () => {
  it('includes the complete UTC day without rounding away sub-millisecond runs', () => {
    const filter = recordPageQuery(
      new URLSearchParams(
        'from=2026-12-19&to=2026-12-19&locked=false&backupKind=differential&storageTargetId=5',
      ),
    )
    expect(filter).toMatchObject({
      dateFrom: '2026-12-19T00:00:00Z',
      dateTo: '2026-12-19T23:59:59.999999999Z',
      locked: false,
      backupKind: 'differential',
      storageTargetId: 5,
    })
  })
  it('preserves paging on opening a log and resets it on filter changes', () => {
    const params = new URLSearchParams('page=4&pageSize=50&taskId=1&status=success')
    const open = changeRecordFilter(params, { recordId: 50 })
    expect(recordPageQuery(open)).toEqual(recordPageQuery(params))
    expect(open.get('recordId')).toBe('50')
    const closed = changeRecordFilter(open, { recordId: undefined })
    expect(closed).toEqual(params)
    expect(recordPageQuery(changeRecordFilter(closed, { status: 'failed' }))).toMatchObject({
      taskId: 1,
      page: 1,
      pageSize: 50,
      status: 'failed',
    })
  })
  it('does not forward invalid page sizes, negative IDs or unknown states', () => {
    expect(
      recordPageQuery(
        new URLSearchParams('page=-4&pageSize=500&status=other&taskId=-1&locked=yes'),
      ),
    ).toMatchObject({
      page: 1,
      pageSize: 20,
      status: undefined,
      taskId: undefined,
      locked: undefined,
    })
  })
})

import { describe, expect, it } from 'vitest'
import { changeRecordFilter, operationPageQuery, recordPageQuery } from './record-filters'

describe('record page filters', () => {
  it('preserves operation pages on detail navigation and scopes filters to each endpoint', () => {
    const params = new URLSearchParams(
      'taskId=6&backupRecordId=4&nodeId=0&destTargetId=2&page=3&pageSize=50&status=failed',
    )
    for (const kind of ['restore', 'verify', 'replication'] as const) {
      const opened = changeRecordFilter(params, { [kind + 'Id']: 9 })
      const query = operationPageQuery(kind, opened)
      expect(query).toMatchObject({
        taskId: 6,
        backupRecordId: 4,
        page: 3,
        pageSize: 50,
        status: 'failed',
      })
      expect(query.nodeId).toBe(kind === 'restore' ? 0 : undefined)
      expect(query.destTargetId).toBe(kind === 'replication' ? 2 : undefined)
      expect(changeRecordFilter(opened, { [kind + 'Id']: undefined })).toEqual(params)
      expect(changeRecordFilter(params, { backupRecordId: 10 }).has('page')).toBe(false)
    }
    expect(
      operationPageQuery('verify', new URLSearchParams('backupRecordId=1e2')).backupRecordId,
    ).toBeUndefined()
  })

  it('filters the original backup node and keeps the explicit Master ID', () => {
    const params = new URLSearchParams('nodeId=7&status=success&page=3')
    expect(recordPageQuery(params)).toMatchObject({ nodeId: 7, status: 'success', page: 3 })
    expect(recordPageQuery(changeRecordFilter(params, { nodeId: 0 }))).toMatchObject({
      nodeId: 0,
      page: 1,
      status: 'success',
    })
    for (const id of ['-1', '', '4294967296', '0x10']) {
      expect(recordPageQuery(new URLSearchParams({ nodeId: id })).nodeId).toBeUndefined()
    }
  })
  it('includes the complete UTC day without rounding away sub-millisecond runs', () => {
    const filter = recordPageQuery(
      new URLSearchParams(
        'from=2026-12-19&to=2026-12-19&locked=false&backupKind=differential&storageTargetId=5&additionalTargetId=9',
      ),
    )
    expect(filter).toMatchObject({
      dateFrom: '2026-12-19T00:00:00Z',
      dateTo: '2026-12-19T23:59:59.999999999Z',
      locked: false,
      backupKind: 'differential',
      storageTargetId: 5,
      additionalTargetId: 9,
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

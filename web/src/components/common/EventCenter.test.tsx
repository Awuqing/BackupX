import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { MemoryRouter } from 'react-router-dom'
import '../../i18n'
import { useEventStore } from '../../stores/events'
import { EventCenter } from './EventCenter'

vi.mock('../../hooks/useEventStream', () => ({ useEventStream: () => 'connected' }))
afterEach(() => {
  cleanup()
  useEventStore.getState().clear()
})

it('filters attention items, links the most specific resource and clears the session', () => {
  const { addEvent } = useEventStore.getState()
  const event = { title: '订单', body: '', timestamp: '2026-04-01T00:00:00Z' }
  addEvent({ ...event, type: 'backup_success', fields: { recordId: 7, taskId: 3 } })
  addEvent({ ...event, type: 'verify_success', fields: { verifyId: 11, backupRecordId: 8 } })
  addEvent({
    ...event,
    type: 'replication_success',
    fields: { replicationId: 12, backupRecordId: 8 },
  })
  addEvent({
    ...event,
    type: 'verify_failed',
    fields: { verifyId: 9, backupRecordId: 7, taskId: 3 },
  })
  addEvent({ ...event, type: 'agent_outdated', fields: { nodeId: '1&x=2' } })
  addEvent({
    ...event,
    type: 'replication_failed',
    fields: { replicationId: 18, backupRecordId: 7, taskId: 3 },
  })
  render(
    <MemoryRouter>
      <EventCenter />
    </MemoryRouter>,
  )
  fireEvent.click(screen.getByRole('button', { name: '实时事件 (6)' }))
  expect(useEventStore.getState().unreadCount).toBe(0)
  expect(screen.getByText('已连接')).toBeInTheDocument()
  expect(screen.getAllByRole('link').map((link) => link.getAttribute('href'))).toEqual([
    '/replication/records?replicationId=18',
    '/verify/records?verifyId=9',
    '/replication/records?replicationId=12',
    '/verify/records?verifyId=11',
    '/backup/records?recordId=7',
  ])
  expect(screen.getByText('验证通过')).toBeInTheDocument()
  expect(screen.getByText('复制成功')).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: /需关注/ }))
  expect(screen.queryByText('验证通过')).not.toBeInTheDocument()
  expect(screen.queryByText('复制成功')).not.toBeInTheDocument()
  expect(screen.queryByText('备份成功')).not.toBeInTheDocument()
  expect(screen.getByText('验证未通过')).toBeInTheDocument()
  fireEvent.click(screen.getByRole('button', { name: '清空本次记录' }))
  expect(screen.getByText('暂无实时事件')).toBeInTheDocument()
})

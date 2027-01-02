import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import { RestoreConfirmModal } from './RestoreConfirmModal'
import type { BackupRecordDetail } from '../../types/backup-records'
import type { BackupTaskDetail } from '../../types/backup-tasks'

afterEach(cleanup)

const record = {
  id: 2,
  taskId: 1,
  status: 'success',
  fileName: 'logs.pitr.tar',
  backupKind: 'binlog',
  mysqlCheckpoint: {
    baselineAt: '2026-11-14T01:00:00Z',
    capturedAt: '2026-11-14T02:00:00Z',
    full: false,
  },
} as BackupRecordDetail
const task = {
  id: 1,
  name: 'MySQL',
  type: 'mysql',
  dbName: '*',
  dbHost: 'db',
  dbPort: 3306,
  dbUser: 'backup',
} as BackupTaskDetail

describe('MySQL point-in-time restore', () => {
  it('converts an explicit timezone to UTC before starting restore', () => {
    const onConfirm = vi.fn()
    render(
      <RestoreConfirmModal
        visible
        loading={false}
        backupRecord={record}
        task={task}
        onCancel={vi.fn()}
        onConfirm={onConfirm}
      />,
    )
    fireEvent.change(screen.getByLabelText('MySQL 恢复时间'), {
      target: { value: '2026-11-14T09:30:00+08:00' },
    })
    fireEvent.click(screen.getByRole('button', { name: '开始恢复' }))
    expect(onConfirm).toHaveBeenCalledWith({ restoreTime: '2026-11-14T01:30:00.000Z' })
  })

  it('rejects missing timezone, out-of-window times and the exclusive endpoint', () => {
    render(
      <RestoreConfirmModal
        visible
        loading={false}
        backupRecord={record}
        task={task}
        onCancel={vi.fn()}
        onConfirm={vi.fn()}
      />,
    )
    for (const value of [
      '2026-11-14T01:30:00',
      '2026-11-14T00:59:59Z',
      '2026-11-14T02:00:00Z',
      'bad',
    ]) {
      fireEvent.change(screen.getByLabelText('MySQL 恢复时间'), { target: { value } })
      expect(screen.getByRole('button', { name: '开始恢复' })).toBeDisabled()
    }
    fireEvent.change(screen.getByLabelText('MySQL 恢复时间'), { target: { value: '' } })
    expect(screen.getByRole('button', { name: '开始恢复' })).toBeEnabled()
  })
})

function fileRestore(
  nodeId: number,
  nodeLocal: boolean,
  taskNode: number,
  source = '/var/data/docs/',
  nodeOS?: string,
) {
  const onConfirm = vi.fn()
  render(
    <RestoreConfirmModal
      visible
      loading={false}
      selectedPaths={nodeLocal ? ['docs/readme'] : undefined}
      backupRecord={{
        ...record,
        backupKind: 'full',
        fileName: 'docs.tar',
        nodeId,
        nodeLocal,
        nodeName: 'Edge',
        nodeOS,
      }}
      task={{ ...task, type: 'file', nodeId: taskNode, sourcePaths: [source] }}
      onCancel={vi.fn()}
      onConfirm={onConfirm}
    />,
  )
  return onConfirm
}
it('keeps a Master backup local after migration and validates custom destinations', () => {
  const onConfirm = fileRestore(0, true, 9)
  expect(screen.getByText('/var/data')).toBeInTheDocument()
  expect(screen.getByText('docs/readme')).toBeInTheDocument()
  fireEvent.click(screen.getByText('指定其他目录'))
  const button = screen.getByRole('button', { name: '开始恢复' })
  const input = screen.getByLabelText('恢复目录')
  for (const value of ['', 'relative', '/tmp/../docs']) {
    fireEvent.change(input, { target: { value } })
    expect(button).toBeDisabled()
  }
  fireEvent.change(input, { target: { value: ' /srv/recovered ' } })
  fireEvent.click(button)
  expect(onConfirm).toHaveBeenCalledWith({ targetPath: '/srv/recovered' })
})
it('routes pooled records to the recorded node and hides local-only controls', () => {
  fileRestore(7, false, 0)
  expect(screen.getByText(/Edge · 远程节点 #7/)).toBeInTheDocument()
  expect(screen.queryByText('指定其他目录')).toBeNull()
})
it('allows custom destinations on explicitly assigned local nodes', () => {
  fileRestore(2, true, 2)
  expect(screen.getByText('指定其他目录')).toBeInTheDocument()
})

it.each([
  ['C:\\daily\\docs', 'C:\\daily'],
  ['C:/daily/docs/', 'C:\\daily'],
  ['D:\\docs', 'D:\\'],
  ['\\\\nas\\share\\docs', '\\\\nas\\share\\'],
  ['//nas/share/site/docs', '\\\\nas\\share\\site'],
  ['/srv/a\\b/docs', '/srv/a\\b'],
])('restores a remote source %s in place on its original node', (source, parent) => {
  const confirm = fileRestore(7, false, 7, source)
  expect(screen.getByText(parent)).toBeVisible()
  expect(screen.queryByText('指定其他目录')).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: '开始恢复' }))
  expect(confirm).toHaveBeenCalledWith({})
})

it.each([
  ['linux', '/srv/orders/.', '/srv'],
  ['linux', '//srv/team/orders', '/srv/team'],
  ['linux', '/srv//./orders/./', '/srv'],
  ['linux', '/srv/a\\b/docs', '/srv/a\\b'],
  ['darwin', '//Users/shared/docs', '/Users/shared'],
  ['windows', '//srv/team/orders', '\\\\srv\\team\\'],
  ['windows', 'C:\\daily\\docs\\.', 'C:\\daily'],
  ['windows', 'D:/./docs/.', 'D:\\'],
])('uses the original %s node to preview %s', (os, source, expected) => {
  const confirm = fileRestore(7, false, 9, source, os)
  expect(screen.getByText(expected)).toBeVisible()
  fireEvent.click(screen.getByRole('button', { name: '开始恢复' }))
  expect(confirm).toHaveBeenCalledWith({})
})

it('normalizes a Linux alternate directory before previewing and submitting it', () => {
  const confirm = fileRestore(0, true, 0, '/srv/orders', 'linux')
  fireEvent.click(screen.getByText('指定其他目录'))
  const input = screen.getByLabelText('恢复目录')
  const button = screen.getByRole('button', { name: '开始恢复' })
  for (const value of ['C:/backup', '/srv/../other']) {
    fireEvent.change(input, { target: { value } })
    expect(button).toBeDisabled()
  }
  fireEvent.change(input, { target: { value: '//srv/./team//out/' } })
  expect(screen.getByText('第一项将写入 /srv/team/out/docs/readme')).toBeVisible()
  fireEvent.click(button)
  expect(confirm).toHaveBeenCalledWith({ targetPath: '/srv/team/out/' })
})

it('previews native Windows paths and keeps new-directory restores below the volume root', () => {
  const confirm = fileRestore(0, true, 0, 'C:\\daily\\docs')
  fireEvent.click(screen.getByText('指定其他目录'))
  fireEvent.click(screen.getByRole('checkbox', { name: '仅写入新目录' }))
  const input = screen.getByLabelText('恢复目录')
  const button = screen.getByRole('button', { name: '开始恢复' })
  for (const value of [
    'D:',
    'D:relative',
    '\\folder',
    '\\\\nas',
    'D:\\',
    '\\\\nas\\share',
    'D:\\.\\',
    'D:/backup\\../docs',
    '\\\\nas\\share\\..\\docs',
  ]) {
    fireEvent.change(input, { target: { value } })
    expect(button).toBeDisabled()
  }
  fireEvent.change(input, { target: { value: ' D:\\restored ' } })
  expect(screen.getByText('第一项将写入 D:\\restored\\docs\\readme')).toBeVisible()
  fireEvent.click(button)
  expect(confirm).toHaveBeenCalledWith({ targetPath: 'D:\\restored', newDirectoryOnly: true })
})

it('allows a Windows SQLite copy but blocks aliases of the original and its sidecars', () => {
  const confirm = vi.fn()
  render(
    <RestoreConfirmModal
      visible
      loading={false}
      backupRecord={{ ...record, backupKind: 'full', nodeId: 0 }}
      task={{ ...task, type: 'sqlite', dbPath: 'C:\\daily\\data.db' }}
      onCancel={vi.fn()}
      onConfirm={confirm}
    />,
  )
  const input = screen.getByLabelText('新数据库文件路径')
  const button = screen.getByRole('button', { name: '开始恢复' })
  for (const value of [
    'c:/daily/DATA.db',
    'C:\\daily\\data.db-wal',
    'C:/DAILY/data.db-SHM',
    'C:\\daily\\data.db-journal',
    'D:\\copy\\',
    'D:\\copy\\.\\test.db',
    'D:\\copy\\\\test.db',
    '\\\\nas\\share',
  ]) {
    fireEvent.change(input, { target: { value } })
    expect(button).toBeDisabled()
  }
  fireEvent.change(input, { target: { value: 'D:/restored/copy.sqlite' } })
  fireEvent.click(button)
  expect(confirm).toHaveBeenCalledWith({ targetPath: 'D:\\restored\\copy.sqlite' })
  fireEvent.change(input, { target: { value: '\\\\nas\\share\\copy.sqlite' } })
  fireEvent.click(button)
  expect(confirm).toHaveBeenLastCalledWith({ targetPath: '\\\\nas\\share\\copy.sqlite' })
})

it('cannot start until the task and successful source are loaded', () => {
  const confirm = vi.fn()
  render(
    <RestoreConfirmModal
      visible
      loading={false}
      backupRecord={record}
      task={null}
      onCancel={vi.fn()}
      onConfirm={confirm}
    />,
  )
  const button = screen.getByRole('button', { name: '开始恢复' })
  expect(button).toBeDisabled()
  fireEvent.click(button)
  expect(confirm).not.toHaveBeenCalled()
})

it('defaults local SQLite to a new file and keeps in-place restore explicit', () => {
  const confirm = vi.fn()
  render(
    <RestoreConfirmModal
      visible
      loading={false}
      backupRecord={{ ...record, backupKind: 'full', nodeId: 0 }}
      task={{ ...task, type: 'sqlite', dbPath: '/srv/ledger.db' }}
      onCancel={vi.fn()}
      onConfirm={confirm}
    />,
  )
  const input = screen.getByLabelText('新数据库文件路径')
  const button = screen.getByRole('button', { name: '开始恢复' })
  for (const value of [
    '',
    'relative',
    '/srv/',
    '/srv/ledger.db',
    '/srv/ledger.db-wal',
    '/srv/../test.db',
  ]) {
    fireEvent.change(input, { target: { value } })
    expect(button).toBeDisabled()
  }
  fireEvent.change(input, { target: { value: '/srv/copy.db' } })
  fireEvent.click(button)
  expect(confirm).toHaveBeenCalledWith({ targetPath: '/srv/copy.db' })
  fireEvent.click(screen.getByText('写回原数据库'))
  expect(screen.getByText(/替换原数据库/)).toBeInTheDocument()
  fireEvent.click(button)
  expect(confirm).toHaveBeenLastCalledWith({})
})

it('requires consent for the reviewed tenant and never silently reuses it', () => {
  const onConfirm = vi.fn()
  const hana = {
    ...task,
    type: 'saphana' as const,
    dbName: 'FIN',
    extraConfig: { viaSystemDB: true },
    updatedAt: '2026-12-01T00:00:00Z',
  }
  const props = {
    visible: true,
    loading: false,
    task: hana,
    backupRecord: { ...record, backupKind: 'full' as const },
    onConfirm,
    onCancel: vi.fn(),
  }
  const view = render(<RestoreConfirmModal {...props} />)
  const destination = screen.getByText('db:3306 / FIN')
  expect(destination.closest('.bx-restore-target')).toHaveTextContent('数据库用户 · backup')
  expect(
    destination.compareDocumentPosition(screen.getByText(record.fileName)) &
      Node.DOCUMENT_POSITION_FOLLOWING,
  ).toBeTruthy()
  const start = screen.getByRole('button', { name: '开始恢复' })
  expect(start).toBeDisabled()
  fireEvent.click(screen.getByRole('checkbox', { name: /租户 FIN 已离线/ }))
  expect(start).toBeEnabled()
  view.rerender(
    <RestoreConfirmModal {...props} task={{ ...hana, updatedAt: '2026-12-02T00:00:00Z' }} />,
  )
  expect(start).toBeDisabled()
  fireEvent.click(screen.getByRole('checkbox', { name: /租户 FIN 已离线/ }))
  fireEvent.click(start)
  expect(onConfirm).toHaveBeenCalledWith({ confirmHanaClearLog: true })
  expect(start).toBeDisabled()
  view.rerender(<RestoreConfirmModal {...props} task={{ ...hana, dbName: 'SYSTEMDB' }} />)
  expect(screen.getByText(/recoverSys.py/)).toBeVisible()
  expect(screen.queryByRole('checkbox')).toBeNull()
  expect(start).toBeDisabled()
  view.rerender(<RestoreConfirmModal {...props} task={{ ...hana, extraConfig: undefined }} />)
  expect(screen.getByText(/核对系统库端口/)).toBeVisible()
  expect(start).toBeDisabled()
})

it('shows the original database next to a conflicting destination and refuses to start', () => {
  const onConfirm = vi.fn()
  render(
    <RestoreConfirmModal
      visible
      loading={false}
      backupRecord={{ ...record, source: { type: 'mongodb', dbName: 'sales' }, backupKind: 'full' }}
      task={{ ...task, type: 'mongodb', dbName: 'orders' }}
      onCancel={vi.fn()}
      onConfirm={onConfirm}
    />,
  )
  expect(screen.getByText('sales')).toBeVisible()
  expect(
    screen.getByText('sales').compareDocumentPosition(screen.getByText(record.fileName)) &
      Node.DOCUMENT_POSITION_FOLLOWING,
  ).toBeTruthy()
  expect(screen.getByText('db:3306 / orders')).toBeVisible()
  expect(screen.getByText(/原始库名与当前任务不一致/)).toBeVisible()
  const button = screen.getByRole('button', { name: '开始恢复' })
  expect(button).toBeDisabled()
  fireEvent.click(button)
  expect(onConfirm).not.toHaveBeenCalled()
})

it('only permits an explicit local destination after a source move', () => {
  const onConfirm = vi.fn()
  const props = {
    visible: true,
    loading: false,
    onConfirm,
    onCancel: vi.fn(),
    task: { ...task, type: 'file' as const, sourcePaths: ['/srv/new'] },
    backupRecord: {
      ...record,
      backupKind: 'full' as const,
      nodeId: 0,
      source: { type: 'file', sourcePaths: ['/srv/old'] },
    },
  }
  const view = render(<RestoreConfirmModal {...props} />)
  expect(screen.getByText('/srv/old')).toBeInTheDocument()
  expect(screen.getAllByText('文件目录')).toHaveLength(1)
  expect(screen.getByRole('radio', { name: '任务默认目录' })).toBeDisabled()
  const button = screen.getByRole('button', { name: '开始恢复' })
  expect(button).toBeDisabled()
  fireEvent.change(screen.getByLabelText('恢复目录'), { target: { value: '/staging' } })
  fireEvent.click(button)
  expect(onConfirm).toHaveBeenCalledWith({ targetPath: '/staging' })
  view.rerender(
    <RestoreConfirmModal
      {...props}
      backupRecord={{ ...props.backupRecord, nodeId: 5, nodeLocal: false }}
    />,
  )
  expect(screen.getByText(/远程任务的源路径已改变/)).toBeInTheDocument()
  expect(button).toBeDisabled()
})

it('defaults recovery to an unused directory and never sends this flag to the original location', () => {
  const onConfirm = vi.fn()
  render(
    <RestoreConfirmModal
      visible
      loading={false}
      preferNewDirectory
      selectedPaths={['docs/readme.txt']}
      backupRecord={{ ...record, backupKind: 'full', nodeId: 0, fileName: 'docs.tar' }}
      task={{ ...task, type: 'file', sourcePaths: ['/var/data/docs'] }}
      onCancel={vi.fn()}
      onConfirm={onConfirm}
    />,
  )
  const submit = screen.getByRole('button', { name: '开始恢复' })
  expect(screen.getByRole('checkbox', { name: '仅写入新目录' })).toBeChecked()
  expect(submit).toBeDisabled()
  const change = (value: string) =>
    fireEvent.change(screen.getByLabelText('恢复目录'), { target: { value } })
  change('/')
  expect(submit).toBeDisabled()
  change('/srv/取回/')
  expect(screen.getByText('第一项将写入 /srv/取回/docs/readme.txt')).toBeVisible()
  fireEvent.click(submit)
  expect(onConfirm).toHaveBeenLastCalledWith({ targetPath: '/srv/取回/', newDirectoryOnly: true })
  fireEvent.click(screen.getByText('任务默认目录'))
  expect(screen.queryByText('仅写入新目录')).toBeNull()
  expect(screen.getByText(/同名数据会被覆盖/)).toBeVisible()
  fireEvent.click(submit)
  expect(onConfirm).toHaveBeenLastCalledWith({})
})

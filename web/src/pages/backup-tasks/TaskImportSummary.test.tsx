import '../../i18n'
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, it } from 'vitest'
import { TaskImportSummary } from './TaskImportSummary'

afterEach(cleanup)

it.each([
  {
    task: { type: 'mysql', sourcePaths: ['/old'], dbPath: '/old.db', dbHost: 'db', dbName: 'app' },
    expected: 'MySQL · Master 本机 · db / app',
  },
  {
    task: { type: 'sqlite', sourcePath: '/old', dbPath: ' /app.db ' },
    expected: 'SQLite · Master 本机 · /app.db',
  },
  {
    task: { type: 'file', sourcePaths: [' ', ' /a ', '/b'], sourcePath: '/old' },
    expected: '文件目录 · Master 本机 · /a, /b',
  },
  {
    task: { type: 'file', sourcePaths: ['  '], sourcePath: '/legacy' },
    expected: '文件目录 · Master 本机 · /legacy',
  },
  {
    task: { type: ' PGSQL ', nodePoolTag: ' ', nodeName: 'worker', dbHost: ' db ', dbName: 'app' },
    expected: 'PostgreSQL · worker · db / app',
  },
])('shows the effective import source for $expected', ({ task, expected }) => {
  render(<TaskImportSummary task={task} preview keepActive={false} />)
  expect(screen.getByText(expected)).toBeInTheDocument()
})

import type { CatalogRow, FilePoint } from '../types/file-recovery'

export function point(id: number, extra: Partial<FilePoint> = {}): FilePoint {
  return {
    id,
    taskId: 1,
    startedAt: '2026-12-12T08:20:00Z',
    nodeId: 0,
    locked: false,
    backupKind: 'full',
    hasManifest: true,
    fileSize: 1024,
    ...extra,
  }
}

export function entry(path: string, extra: Partial<CatalogRow> = {}): CatalogRow {
  return {
    path,
    isDir: false,
    mode: 420,
    size: 18,
    files: 1,
    modifiedAt: '2026-12-08T10:20:00Z',
    ...extra,
  }
}

import { getStorageTargetTypeLabel } from '../../components/storage-targets/field-config'
import type { StorageTargetSummary } from '../../types/storage-targets'
import { capacity } from './capacity'
import type { TargetUsage } from './useTargetInventory'

export const targetViews = ['all', 'starred', 'attention', 'failed', 'disabled'] as const
export function matchesTarget(target: StorageTargetSummary, usage: TargetUsage, view: string) {
  switch (view) {
    case 'starred':
      return target.starred
    case 'disabled':
      return !target.enabled
    case 'failed':
      return target.lastTestStatus === 'failed'
    case 'attention': {
      const info = capacity(usage, target.quotaBytes)
      return (
        target.enabled && (target.lastTestStatus === 'failed' || info.warning || info.unavailable)
      )
    }
    default:
      return true
  }
}

export function scopeTargets(targets: StorageTargetSummary[], params: URLSearchParams) {
  const keyword = params.get('q')?.trim().toLowerCase()
  const type = params.get('type')
  const id = params.get('storageTargetId')
  return targets.filter(
    (target) =>
      (!id || String(target.id) === id) &&
      (!type || type === target.type) &&
      (!keyword ||
        [target.name, target.type, target.description, getStorageTargetTypeLabel(target.type)].some(
          (field) => field?.toLowerCase().includes(keyword),
        )),
  )
}

import type { TargetUsage } from './useTargetInventory'

export function capacity(usage: TargetUsage, quota = 0) {
  const disk = usage?.diskUsage
  const total = disk?.total ?? 0
  const used = disk?.used ?? (disk?.free != null && disk.free >= 0 ? total - disk.free : undefined)
  const physical = total > 0 && used != null && used >= 0
  const recorded = usage?.totalSize ?? 0
  const quotaRate = usage && quota > 0 ? recorded / quota : undefined
  const rate = physical ? used / total : quotaRate
  const quotaWarning = quotaRate != null && quotaRate >= 0.85
  const diskWarning = physical && rate != null && rate >= 0.85
  return {
    physical,
    rate,
    diskWarning,
    quotaWarning,
    used: physical ? used : recorded,
    total: physical ? total : quota,
    warning: diskWarning || quotaWarning,
    unavailable: usage === null || !!usage?.capacityError || !!usage?.capacityFailed,
  }
}

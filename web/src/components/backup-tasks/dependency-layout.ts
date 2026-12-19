// 逐层排列有向依赖，让一个任务始终位于其所有上游的右侧。
// 同层按 ID 排序，状态刷新或服务端排序改变时保持位置稳定。
export function dependencyLayout(links: { source: string; target: string }[]) {
  const downstream = new Map<string, string[]>()
  const incoming = new Map<string, number>()
  for (const { source, target } of links) {
    if (!downstream.has(source)) downstream.set(source, [])
    downstream.get(source)?.push(target)
    if (!incoming.has(source)) incoming.set(source, 0)
    incoming.set(target, (incoming.get(target) ?? 0) + 1)
  }
  const positions: { id: string; x: number; y: number }[] = []
  let column = 0
  let layer = [...incoming.keys()].filter((id) => !incoming.get(id))
  while (incoming.size) {
    // 遇到旧数据中的循环依赖时仍展示其余节点。
    if (!layer.length) layer = [...incoming.keys()]
    layer.sort((a, b) => Number(a) - Number(b))
    const next: string[] = []
    layer.forEach((id, row) => {
      positions.push({ id, x: column * 170, y: (row - (layer.length - 1) / 2) * 112 })
      incoming.delete(id)
      for (const target of downstream.get(id) ?? []) {
        const count = incoming.get(target)
        if (!count) continue
        incoming.set(target, count - 1)
        if (count === 1) next.push(target)
      }
    })
    column++
    layer = next
  }
  return positions
}

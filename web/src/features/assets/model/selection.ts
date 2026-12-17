/**
 * 选中集合纯逻辑（本地投影，不入库、不进导出）。
 * 替换 / 切换 / 追加 / 移除 / Shift 连选区间，七条口径全部可单测。
 */

export function isSelected(selected: readonly string[], id: string): boolean {
  return selected.includes(id)
}

export function toggleInSelection(selected: readonly string[], id: string): string[] {
  return isSelected(selected, id)
    ? selected.filter((item) => item !== id)
    : [...selected, id]
}

export function addToSelection(selected: readonly string[], ids: readonly string[]): string[] {
  const next = [...selected]
  for (const id of ids) {
    if (!next.includes(id)) next.push(id)
  }
  return next
}

export function removeFromSelection(selected: readonly string[], ids: readonly string[]): string[] {
  const removed = new Set(ids)
  return selected.filter((item) => !removed.has(item))
}

/**
 * Shift 连选：以锚点与当前项在可见列表中的区间为准，与现有选区取并集。
 * 锚点或当前项不在可见列表时，退化为只选中当前项。
 */
export function selectRange(
  visibleIds: readonly string[],
  anchorId: string,
  currentId: string,
  selected: readonly string[],
): string[] {
  const anchorIndex = visibleIds.indexOf(anchorId)
  const currentIndex = visibleIds.indexOf(currentId)
  if (anchorIndex === -1 || currentIndex === -1) {
    return addToSelection(selected, [currentId])
  }
  const lo = Math.min(anchorIndex, currentIndex)
  const hi = Math.max(anchorIndex, currentIndex)
  const range = visibleIds.slice(lo, hi + 1)
  return addToSelection(selected, range)
}

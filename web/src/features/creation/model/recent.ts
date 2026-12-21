import { filterAndSortCanvases, type CanvasSummary } from '@/features/canvas'

/** 首页最多展示两行三列；只消费摘要，不分页、不复制画布目录 CRUD。 */
export const RECENT_CANVAS_LIMIT = 6

/** 最近访问画布：复用画布目录的 updatedAt 降序投影，再截取首页上限。 */
export function selectRecentCanvases(
  canvases: readonly CanvasSummary[],
  limit: number = RECENT_CANVAS_LIMIT,
): CanvasSummary[] {
  const bounded = Math.max(0, limit)
  if (bounded === 0) return []
  return filterAndSortCanvases(canvases, { keyword: '', sort: 'updated' }).slice(0, bounded)
}

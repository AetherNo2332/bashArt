/**
 * 画布目录列表模型（纯函数 / 纯类型）。
 *
 * 不含 IO：列表读取、创建、重命名、删除全部经 `model/ports.ts` 声明的端口注入；
 * 本文件只做关键词过滤与排序，供页面 / hook 派生展示结果。
 */

export type CanvasSort = 'updated' | 'name' | 'nodes'

export interface CanvasSummary {
  id: string
  title: string
  nodeCount: number
  /** ISO 时间戳。 */
  createdAt: string
  /** ISO 时间戳。 */
  updatedAt: string
  projectId?: string | null
}

export type CanvasLibraryFailureReason =
  | 'unavailable'
  | 'unauthenticated'
  | 'forbidden'
  | 'not_found'
  | 'conflict'
  | 'invalid'
  | 'unknown'

export type CanvasCreateResult =
  | { ok: true; canvasId: string }
  | { ok: false; reason: CanvasLibraryFailureReason }

export type CanvasWriteResult =
  | { ok: true }
  | { ok: false; reason: CanvasLibraryFailureReason }

export interface CanvasLibraryQuery {
  keyword: string
  sort: CanvasSort
}

function parseTimestamp(value: string): number {
  const time = Date.parse(value)
  return Number.isNaN(time) ? 0 : time
}

function titleCompare(a: CanvasSummary, b: CanvasSummary): number {
  return a.title.localeCompare(b.title)
}

/**
 * 关键词过滤 + 排序。
 *
 * - 关键词 trim 后大小写不敏感匹配标题；空关键词不过滤；
 * - 不修改入参（返回新数组）；
 * - `updated` 按 updatedAt 降序（解析失败按 0）；`name` 按标题 localeCompare；
 *   `nodes` 按节点数降序；并列再按可预期的次键（时间 / 标题）稳定排序。
 */
export function filterAndSortCanvases(
  canvases: readonly CanvasSummary[],
  query: CanvasLibraryQuery,
): CanvasSummary[] {
  const keyword = query.keyword.trim().toLowerCase()
  const matched = canvases.filter((canvas) => {
    if (!keyword) return true
    return canvas.title.toLowerCase().includes(keyword)
  })

  matched.sort((a, b) => {
    switch (query.sort) {
      case 'name': {
        const byTitle = titleCompare(a, b)
        return byTitle !== 0 ? byTitle : parseTimestamp(b.updatedAt) - parseTimestamp(a.updatedAt)
      }
      case 'nodes': {
        const byNodes = b.nodeCount - a.nodeCount
        if (byNodes !== 0) return byNodes
        const byTime = parseTimestamp(b.updatedAt) - parseTimestamp(a.updatedAt)
        return byTime !== 0 ? byTime : titleCompare(a, b)
      }
      case 'updated':
      default: {
        const byTime = parseTimestamp(b.updatedAt) - parseTimestamp(a.updatedAt)
        return byTime !== 0 ? byTime : titleCompare(a, b)
      }
    }
  })

  return matched
}

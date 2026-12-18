import type { CanvasNode } from './types'
import { nodeRect, type WorldRect } from './geometry'

/**
 * 均匀网格空间索引（纯 TS，不感知 React / DOM）。
 *
 * 节点按 `nodeRect` 插入其覆盖的所有格；`queryRect` 只回候选 id，
 * 精确相交由调用方完成。节点数低于阈值时走线性快路径（D7）。
 */

/** 默认格宽（世界单位）。 */
export const DEFAULT_CELL_SIZE = 512
/** 节点数低于该阈值时 `queryRect` 直接线性返回全部 id。 */
export const LINEAR_QUERY_THRESHOLD = 64

export interface SpatialGrid {
  /** 候选节点 id（调用方做精确相交）；同一 id 不重复出现。 */
  queryRect(rect: WorldRect): string[]
  /** 网格内节点数。 */
  readonly size: number
}

export function buildSpatialGrid(
  nodes: readonly CanvasNode[],
  cellSize: number = DEFAULT_CELL_SIZE,
): SpatialGrid {
  const size = nodes.length
  const cell = Number.isFinite(cellSize) && cellSize > 0 ? cellSize : DEFAULT_CELL_SIZE

  // 小规模：线性扫描，避免建网格的固定开销。
  if (size < LINEAR_QUERY_THRESHOLD) {
    const allIds = nodes.map((node) => node.id)
    return {
      size,
      queryRect: () => allIds,
    }
  }

  const buckets = new Map<string, string[]>()
  const cellKey = (col: number, row: number) => `${col},${row}`

  for (const node of nodes) {
    const rect = nodeRect(node)
    const col0 = Math.floor(rect.x / cell)
    const col1 = Math.floor((rect.x + rect.width) / cell)
    const row0 = Math.floor(rect.y / cell)
    const row1 = Math.floor((rect.y + rect.height) / cell)
    for (let col = col0; col <= col1; col++) {
      for (let row = row0; row <= row1; row++) {
        const key = cellKey(col, row)
        const bucket = buckets.get(key)
        if (bucket) bucket.push(node.id)
        else buckets.set(key, [node.id])
      }
    }
  }

  return {
    size,
    queryRect(rect) {
      const col0 = Math.floor(rect.x / cell)
      const col1 = Math.floor((rect.x + rect.width) / cell)
      const row0 = Math.floor(rect.y / cell)
      const row1 = Math.floor((rect.y + rect.height) / cell)
      const seen = new Set<string>()
      for (let col = col0; col <= col1; col++) {
        for (let row = row0; row <= row1; row++) {
          const bucket = buckets.get(cellKey(col, row))
          if (!bucket) continue
          for (const id of bucket) seen.add(id)
        }
      }
      return [...seen]
    },
  }
}

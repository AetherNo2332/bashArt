import { describe, expect, test } from 'bun:test'
import type { CanvasNode } from './types'
import {
  nodeIdsIntersect,
  nodeIdsWithin,
  rectContains,
  rectFromPoints,
  rectIntersects,
  type WorldRect,
} from './geometry'

/** 节点 = 字段装配视图；几何只读 fields.x/y/width/height。 */
function node(id: string, x: number, y: number, width: number, height: number): CanvasNode {
  return {
    id,
    type: 'text',
    rawType: 'text',
    scopeId: null,
    version: 1,
    fields: { x, y, width, height },
    settings: {},
    runtime: {},
    slots: {},
  }
}

const box: WorldRect = { x: 0, y: 0, width: 100, height: 100 }

describe('框选命中几何：contain 与 intersect', () => {
  test('contain：四边完全在内（含贴边）才算命中', () => {
    expect(rectContains(box, { x: 10, y: 10, width: 20, height: 20 })).toBe(true)
    expect(rectContains(box, { x: 0, y: 0, width: 50, height: 50 })).toBe(true)
    // 部分越界、仅贴住右边、反包框、完全在框外 → 都不算
    expect(rectContains(box, { x: 90, y: 90, width: 20, height: 20 })).toBe(false)
    expect(rectContains(box, { x: 100, y: 0, width: 20, height: 20 })).toBe(false)
    expect(rectContains(box, { x: -10, y: -10, width: 200, height: 200 })).toBe(false)
    expect(rectContains(box, { x: 200, y: 200, width: 20, height: 20 })).toBe(false)
  })

  test('intersect：严格相交，仅贴边不算命中', () => {
    expect(rectIntersects(box, { x: 10, y: 10, width: 20, height: 20 })).toBe(true)
    expect(rectIntersects(box, { x: 90, y: 90, width: 20, height: 20 })).toBe(true)
    expect(rectIntersects(box, { x: -10, y: -10, width: 200, height: 200 })).toBe(true)
    // 只贴住右边界：node.left === box.right → 严格不等号不成立
    expect(rectIntersects(box, { x: 100, y: 0, width: 20, height: 20 })).toBe(false)
    // 只贴住下边界：node.top === box.bottom
    expect(rectIntersects(box, { x: 0, y: 100, width: 20, height: 20 })).toBe(false)
    expect(rectIntersects(box, { x: 200, y: 200, width: 20, height: 20 })).toBe(false)
  })

  test('同一批节点：contain 与 intersect 命中集合不同', () => {
    const nodes = [
      node('inside', 10, 10, 20, 20),
      node('overlap', 90, 90, 20, 20),
      node('touch', 100, 0, 20, 20),
      node('far', 200, 200, 20, 20),
    ]
    expect(nodeIdsWithin(nodes, box)).toEqual(['inside'])
    expect(nodeIdsIntersect(nodes, box)).toEqual(['inside', 'overlap'])
  })

  test('rectFromPoints 规范化矩形：左右/上下反向拖得到同一框', () => {
    expect(rectFromPoints({ x: 80, y: 60 }, { x: 20, y: 10 })).toEqual({
      x: 20, y: 10, width: 60, height: 50,
    })
    expect(rectFromPoints({ x: 20, y: 10 }, { x: 80, y: 60 })).toEqual({
      x: 20, y: 10, width: 60, height: 50,
    })
  })
})

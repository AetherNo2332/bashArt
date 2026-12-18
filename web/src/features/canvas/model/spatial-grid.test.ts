import { describe, expect, test } from 'bun:test'
import type { CanvasNode } from './types'
import { nodeRect, rectIntersects, type WorldRect } from './geometry'
import { buildSpatialGrid, LINEAR_QUERY_THRESHOLD } from './spatial-grid'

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

/** 固定种子 LCG（mulberry32），保证对拍可复现；不使用 Math.random。 */
function prng(seed: number): () => number {
  let state = seed
  return () => {
    state |= 0
    state = (state + 0x6d2b79f5) | 0
    let t = Math.imul(state ^ (state >>> 15), 1 | state)
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

/** 暴力遍历：与查询矩形严格相交的节点 id。 */
function bruteForce(nodes: readonly CanvasNode[], rect: WorldRect): Set<string> {
  const hit = new Set<string>()
  for (const candidate of nodes) {
    if (rectIntersects(rect, nodeRect(candidate))) hit.add(candidate.id)
  }
  return hit
}

function randomNodes(random: () => number, count: number): CanvasNode[] {
  const nodes: CanvasNode[] = []
  for (let index = 0; index < count; index++) {
    const x = Math.round(random() * 4000 - 2000)
    const y = Math.round(random() * 4000 - 2000)
    const width = Math.round(random() * 200 + 20)
    const height = Math.round(random() * 200 + 20)
    nodes.push(node(`n${index}`, x, y, width, height))
  }
  return nodes
}

describe('buildSpatialGrid 线性快路径（节点数低于阈值）', () => {
  test('候选返回全部 id，不重复；查询矩形不参与过滤', () => {
    const nodes = [node('a', 0, 0, 10, 10), node('b', 3000, 3000, 10, 10)]
    const grid = buildSpatialGrid(nodes)
    expect(grid.size).toBe(2)
    expect(grid.queryRect({ x: 0, y: 0, width: 100, height: 100 })).toEqual(['a', 'b'])
  })

  test('空节点列表：查询返回空数组', () => {
    const grid = buildSpatialGrid([])
    expect(grid.queryRect({ x: 0, y: 0, width: 100, height: 100 })).toEqual([])
  })
})

describe('buildSpatialGrid 网格路径（达到阈值）', () => {
  test('随机对拍：暴力遍历命中的节点无一遗漏，候选无重复', () => {
    const random = prng(20261216)
    const nodes = randomNodes(random, LINEAR_QUERY_THRESHOLD + 128)
    const grid = buildSpatialGrid(nodes)

    for (let round = 0; round < 200; round++) {
      const rect: WorldRect = {
        x: Math.round(random() * 4000 - 2000),
        y: Math.round(random() * 4000 - 2000),
        width: Math.round(random() * 500 + 20),
        height: Math.round(random() * 500 + 20),
      }
      const expected = bruteForce(nodes, rect)
      const candidates = grid.queryRect(rect)

      // 无重复 id
      expect(new Set(candidates).size).toBe(candidates.length)
      // 完备性：暴力命中必须都是候选（候选是超集，精确相交由调用方过滤）
      for (const id of expected) expect(candidates).toContain(id)
    }
  })

  test('跨多格的节点只出现一次；远处节点不入选', () => {
    const nodes = randomNodes(prng(11), LINEAR_QUERY_THRESHOLD)
    nodes.push(node('spans', -300, -300, 900, 900))
    nodes.push(node('near', 100, 100, 50, 50))
    nodes.push(node('far', 5000, 5000, 50, 50))
    const grid = buildSpatialGrid(nodes, 256)
    const candidates = grid.queryRect({ x: 0, y: 0, width: 200, height: 200 })
    expect(candidates).toContain('spans')
    expect(candidates).toContain('near')
    expect(candidates).not.toContain('far')
    expect(new Set(candidates).size).toBe(candidates.length)
  })

  test('查询矩形落在空白区域：候选为空', () => {
    const random = prng(42)
    const nodes = randomNodes(random, LINEAR_QUERY_THRESHOLD + 64)
    const grid = buildSpatialGrid(nodes)
    const candidates = grid.queryRect({ x: 9000, y: 9000, width: 100, height: 100 })
    expect(candidates).toEqual([])
  })

  test('自定义格宽：size 记录节点数', () => {
    const nodes = randomNodes(prng(7), LINEAR_QUERY_THRESHOLD + 10)
    const grid = buildSpatialGrid(nodes, 128)
    expect(grid.size).toBe(nodes.length)
  })
})

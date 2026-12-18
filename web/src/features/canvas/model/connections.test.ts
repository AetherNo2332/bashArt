import { describe, expect, test } from 'bun:test'
import {
  draftPath,
  edgePath,
  findSnapTarget,
  labelAnchor,
  portAnchor,
  portHandleSize,
  snapRadiusWorld,
  SNAP_RADIUS_SCREEN,
  visibleEdges,
  visibleWorldRect,
  type PortSide,
} from './connections'
import type { CanvasNode } from './types'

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

describe('portAnchor', () => {
  test('source 取右中，target 取左中；Y 恒为边垂直中心', () => {
    const rect = { x: 100, y: 40, width: 120, height: 80 }
    expect(portAnchor(rect, 'source')).toEqual({ x: 220, y: 80 })
    expect(portAnchor(rect, 'target')).toEqual({ x: 100, y: 80 })
  })
})

describe('edgePath 三次贝塞尔', () => {
  test('水平距离小时曲率取下限 50', () => {
    const geo = edgePath({ x: 0, y: 0 }, { x: 20, y: 10 })
    expect(geo.curvature).toBe(50)
    expect(geo.pathD).toBe('M 0 0 C 50 0, -30 10, 20 10')
  })

  test('水平距离大时曲率为 dx * 0.5', () => {
    const geo = edgePath({ x: 0, y: 0 }, { x: 200, y: 0 })
    expect(geo.curvature).toBe(100)
    expect(geo.pathD).toBe('M 0 0 C 100 0, 100 0, 200 0')
  })

  test('start/end 原样回传', () => {
    const geo = edgePath({ x: 1, y: 2 }, { x: 3, y: 4 })
    expect(geo.start).toEqual({ x: 1, y: 2 })
    expect(geo.end).toEqual({ x: 3, y: 4 })
  })
})

describe('draftPath 草稿线', () => {
  test('source 拖出：起点为端口锚点，终点跟随指针', () => {
    expect(draftPath({ x: 220, y: 80 }, { x: 300, y: 120 }, 'source')).toBe(
      'M 220 80 C 260 80, 260 120, 300 120',
    )
  })

  test('target 拖出：起点跟随指针，终点为端口锚点', () => {
    // distance = |100 - 40| = 60；控制点偏移 distance * 0.5 = 30。
    expect(draftPath({ x: 100, y: 80 }, { x: 40, y: 120 }, 'target')).toBe(
      'M 40 120 C 70 120, 70 80, 100 80',
    )
  })
})

describe('labelAnchor', () => {
  test('直线段中点落在线上，Y 上移 4', () => {
    const geo = edgePath({ x: 0, y: 0 }, { x: 200, y: 0 })
    const anchor = labelAnchor(geo)
    expect(anchor.x).toBeCloseTo(100)
    expect(anchor.y).toBeCloseTo(-4)
  })
})

describe('portHandleSize 加号圆尺寸', () => {
  test('下限 20；缩小到 k<0.4 后随 8/k 放大', () => {
    expect(portHandleSize(1)).toBe(20)
    expect(portHandleSize(0.25)).toBe(32)
    expect(portHandleSize(0.05)).toBe(160)
  })
})

describe('snapRadiusWorld 吸附半径', () => {
  test('世界半径 = 56 / k，k 下限 0.05', () => {
    expect(snapRadiusWorld(1)).toBe(SNAP_RADIUS_SCREEN)
    expect(snapRadiusWorld(0.5)).toBe(112)
    expect(snapRadiusWorld(0.01)).toBe(SNAP_RADIUS_SCREEN / 0.05)
  })
})

describe('visibleEdges 视口裁剪', () => {
  const nodes = [node('a', 0, 0, 100, 100), node('b', 500, 0, 100, 100), node('c', 0, 500, 100, 100)]
  const edges = [
    { id: 'a->b', from: 'a', to: 'b', labels: [], source: 'derived' as const },
    { id: 'a->c', from: 'a', to: 'c', labels: [], source: 'derived' as const },
    { id: 'a->missing', from: 'a', to: 'missing', labels: [], source: 'derived' as const },
  ]

  test('两端都在 retain 矩形内才保留；端点缺失丢弃', () => {
    const visible = visibleEdges(edges, nodes, visibleWorldRect({ x: 0, y: 0, scale: 1 }, { width: 700, height: 700 }))
    expect(visible.map((edge) => edge.id)).toEqual(['a->b', 'a->c'])
  })

  test('一端离屏即丢弃', () => {
    const visible = visibleEdges(edges, nodes, { x: 0, y: 0, width: 200, height: 200 })
    expect(visible.map((edge) => edge.id)).toEqual([])
  })
})

describe('findSnapTarget 吸附命中', () => {
  const nodes = [node('a', 0, 0, 100, 100), node('b', 300, 0, 100, 100)]

  test('指针落在主体内直接命中', () => {
    expect(findSnapTarget(nodes, { x: 350, y: 50 }, 10, 'a', 'source')).toBe('b')
  })

  test('主体外测对侧端口圆，半径内命中', () => {
    // b 的 target 锚点 = (300, 50)；指针在半径 56 世界内。
    expect(findSnapTarget(nodes, { x: 260, y: 50 }, 56, 'a', 'source')).toBe('b')
  })

  test('半径外不命中；自连被排除', () => {
    expect(findSnapTarget(nodes, { x: 0, y: 500 }, 56, 'a', 'source')).toBeNull()
    expect(findSnapTarget(nodes, { x: 50, y: 50 }, 56, 'a', 'source')).toBeNull()
  })

  test('target 侧拖出时候选锚点为 source 右中', () => {
    const side: PortSide = 'target'
    // b 的 source 锚点 = (400, 50)；指针在右侧半径内。
    expect(findSnapTarget(nodes, { x: 430, y: 50 }, 56, 'a', side)).toBe('b')
  })
})

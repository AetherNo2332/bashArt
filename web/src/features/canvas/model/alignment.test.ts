import { describe, expect, test } from 'bun:test'
import { computeSnap, type SizeRect } from './alignment'

const THRESHOLD = 7

function rect(x: number, y: number, width = 80, height = 60): SizeRect {
  return { x, y, width, height }
}

describe('computeSnap X 锚点（竖线）', () => {
  test('左对齐：移动矩形左边靠到对方左边', () => {
    const moving = rect(100, 0)
    const other = rect(104, 10, 50, 60)
    const result = computeSnap(moving, [other], THRESHOLD)
    expect(result.dx).toBe(4)
    expect(result.guides).toEqual([
      { orientation: 'x', position: 104, start: 0, end: 70 },
    ])
  })

  test('中对齐：移动矩形中心靠到对方中心', () => {
    const moving = rect(60, 0)
    const other = rect(56, 0)
    const result = computeSnap(moving, [other], THRESHOLD)
    expect(result.dx).toBe(-4)
    expect(result.guides[0]?.orientation).toBe('x')
    expect(result.guides[0]?.position).toBe(96)
  })

  test('右对齐：移动矩形右边靠到对方右边', () => {
    const moving = rect(100, 0)
    const other = rect(74, 0, 100, 60)
    const result = computeSnap(moving, [other], THRESHOLD)
    expect(result.dx).toBe(-6)
    expect(result.guides[0]?.position).toBe(174)
  })
})

describe('computeSnap Y 锚点（横线）', () => {
  test('上对齐：移动矩形顶边靠到对方顶边', () => {
    const moving = rect(0, 50)
    const other = rect(0, 53, 50, 30)
    const result = computeSnap(moving, [other], THRESHOLD)
    expect(result.dy).toBe(3)
    expect(result.guides).toEqual([
      { orientation: 'y', position: 53, start: 0, end: 80 },
    ])
  })

  test('中对齐：移动矩形中线靠到对方中线', () => {
    const moving = rect(0, 30)
    const other = rect(0, 42, 50, 30)
    const result = computeSnap(moving, [other], THRESHOLD)
    expect(result.dy).toBe(-3)
    expect(result.guides[0]?.orientation).toBe('y')
    expect(result.guides[0]?.position).toBe(57)
  })

  test('下对齐：移动矩形底边靠到对方底边', () => {
    const moving = rect(0, 60)
    const other = rect(0, 95, 50, 30)
    const result = computeSnap(moving, [other], THRESHOLD)
    expect(result.dy).toBe(5)
    expect(result.guides[0]?.position).toBe(125)
  })
})

describe('computeSnap 阈值边界', () => {
  test('恰好等于阈值：吸附', () => {
    const moving = rect(100, 0)
    const other = rect(107, 0)
    const result = computeSnap(moving, [other], THRESHOLD)
    expect(result.dx).toBe(7)
    expect(result.guides).toHaveLength(1)
  })

  test('超过阈值 0.01：不吸附', () => {
    const moving = rect(100, 0)
    const other = rect(107.01, 0)
    const result = computeSnap(moving, [other], THRESHOLD)
    expect(result.dx).toBe(0)
    expect(result.guides).toHaveLength(0)
  })
})

describe('computeSnap 无对齐', () => {
  test('距离超出阈值：零位移、不出辅助线', () => {
    const moving = rect(0, 0)
    const other = rect(500, 400)
    const result = computeSnap(moving, [other], THRESHOLD)
    expect(result).toEqual({ dx: 0, dy: 0, guides: [] })
  })

  test('两个方向同时命中：各出一条线', () => {
    const moving = rect(100, 50, 80, 60)
    const other = rect(104, 53, 50, 30)
    const result = computeSnap(moving, [other], THRESHOLD)
    expect(result.dx).toBe(4)
    expect(result.dy).toBe(3)
    expect(result.guides).toHaveLength(2)
  })
})

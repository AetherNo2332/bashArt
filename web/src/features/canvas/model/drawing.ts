/**
 * 绘图笔画的序列化 / 解析（纯函数：不引 React、不碰 DOM、不碰 store）。
 *
 * 笔画以归一化坐标 0..1000 序列化成 JSON 字符串，存节点 `content.drawing`。
 * 形状由前端定义：`DrawingStroke[]`，每笔是有序点列。
 */
// D-CANVAS-05 自研 SVG 折线，无图形编辑/多页/导出；drawing JSON 形状将来要版本化；见 docs/build/canvas-node-types-batch-2026-12-15.md §10

export interface DrawingPoint {
  x: number
  y: number
}

export type DrawingStroke = readonly DrawingPoint[]

/** 笔画以归一化坐标 0..1000 序列化成 JSON 字符串（存 content.drawing）。 */
export function serializeDrawing(strokes: readonly DrawingStroke[]): string {
  return JSON.stringify(strokes)
}

function isValidPoint(value: unknown): value is DrawingPoint {
  if (typeof value !== 'object' || value === null) return false
  const point = value as Record<string, unknown>
  return (
    typeof point.x === 'number' &&
    Number.isFinite(point.x) &&
    typeof point.y === 'number' &&
    Number.isFinite(point.y)
  )
}

/** 容错解析：空串 / 非法 JSON / 形状不符一律返回 []。 */
export function parseDrawing(text: string | undefined | null): DrawingStroke[] {
  if (typeof text !== 'string' || text === '') return []
  let parsed: unknown
  try {
    parsed = JSON.parse(text)
  } catch {
    return []
  }
  if (!Array.isArray(parsed)) return []
  const strokes: DrawingStroke[] = []
  for (const stroke of parsed) {
    if (!Array.isArray(stroke)) return []
    const points: DrawingPoint[] = []
    for (const point of stroke) {
      if (!isValidPoint(point)) return []
      points.push(point)
    }
    strokes.push(points)
  }
  return strokes
}

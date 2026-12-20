import { describe, expect, test } from 'bun:test'
import type { CanvasSummary } from '@/features/canvas'
import { RECENT_CANVAS_LIMIT, selectRecentCanvases } from './recent'

function canvas(id: string, updatedAt: string): CanvasSummary {
  return {
    id,
    title: `Canvas ${id}`,
    nodeCount: 1,
    createdAt: '2026-12-01T00:00:00Z',
    updatedAt,
  }
}

describe('selectRecentCanvases', () => {
  test('按 updatedAt 降序，截取首页上限且不改写入参', () => {
    const input = [
      canvas('old', '2026-12-18T00:00:00Z'),
      canvas('newest', '2026-12-20T00:00:00Z'),
      canvas('middle', '2026-12-19T00:00:00Z'),
    ]
    const selected = selectRecentCanvases(input)
    expect(selected.map((item) => item.id)).toEqual(['newest', 'middle', 'old'])
    expect(input.map((item) => item.id)).toEqual(['old', 'newest', 'middle'])
  })

  test('最多返回 RECENT_CANVAS_LIMIT 项；limit=0 返回空数组', () => {
    const input = Array.from({ length: RECENT_CANVAS_LIMIT + 2 }, (_, index) =>
      canvas(`c${index}`, `2026-12-${String(10 + index).padStart(2, '0')}T00:00:00Z`),
    )
    expect(selectRecentCanvases(input)).toHaveLength(RECENT_CANVAS_LIMIT)
    expect(selectRecentCanvases(input, 0)).toEqual([])
  })
})

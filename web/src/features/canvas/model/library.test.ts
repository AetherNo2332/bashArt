import { describe, expect, test } from 'bun:test'
import { filterAndSortCanvases, type CanvasSummary, type CanvasLibraryQuery } from './library'

function makeCanvas(overrides: Partial<CanvasSummary> & { id: string }): CanvasSummary {
  return {
    title: overrides.id,
    nodeCount: 0,
    createdAt: '2026-01-01T00:00:00.000Z',
    updatedAt: '2026-01-01T00:00:00.000Z',
    ...overrides,
  }
}

const QUERY: CanvasLibraryQuery = { keyword: '', sort: 'updated' }

describe('filterAndSortCanvases 关键词过滤', () => {
  test('空关键词不过滤，保留全部', () => {
    const input = [makeCanvas({ id: 'a' }), makeCanvas({ id: 'b' })]
    expect(filterAndSortCanvases(input, QUERY)).toHaveLength(2)
  })

  test('trim 后大小写不敏感匹配标题', () => {
    const input = [
      makeCanvas({ id: 'a', title: 'Summer Plan' }),
      makeCanvas({ id: 'b', title: 'winter Draft' }),
    ]
    const result = filterAndSortCanvases(input, { keyword: '  summer ', sort: 'updated' })
    expect(result.map((canvas) => canvas.id)).toEqual(['a'])
  })

  test('部分匹配即命中；不匹配被排除', () => {
    const input = [
      makeCanvas({ id: 'a', title: 'Hero Shot' }),
      makeCanvas({ id: 'b', title: 'Outtake Reel' }),
    ]
    const result = filterAndSortCanvases(input, { keyword: 'shot', sort: 'updated' })
    expect(result.map((canvas) => canvas.id)).toEqual(['a'])
  })
})

describe('filterAndSortCanvases 排序', () => {
  test('updated：按 updatedAt 降序，解析失败按 0', () => {
    const input = [
      makeCanvas({ id: 'old', updatedAt: '2026-01-01T00:00:00.000Z' }),
      makeCanvas({ id: 'new', updatedAt: '2026-06-01T00:00:00.000Z' }),
      makeCanvas({ id: 'broken', updatedAt: 'not-a-date' }),
    ]
    const result = filterAndSortCanvases(input, { keyword: '', sort: 'updated' })
    expect(result.map((canvas) => canvas.id)).toEqual(['new', 'old', 'broken'])
  })

  test('name：按标题 localeCompare，并列回退到更新时间降序', () => {
    const input = [
      makeCanvas({ id: 'a', title: 'B', updatedAt: '2026-01-01T00:00:00.000Z' }),
      makeCanvas({ id: 'b', title: 'A', updatedAt: '2026-01-02T00:00:00.000Z' }),
      makeCanvas({ id: 'c', title: 'A', updatedAt: '2026-01-03T00:00:00.000Z' }),
    ]
    const result = filterAndSortCanvases(input, { keyword: '', sort: 'name' })
    expect(result.map((canvas) => canvas.id)).toEqual(['c', 'b', 'a'])
  })

  test('nodes：按节点数降序，并列再按时间降序 / 标题', () => {
    const input = [
      makeCanvas({ id: 'a', nodeCount: 2, title: 'Z', updatedAt: '2026-01-01T00:00:00.000Z' }),
      makeCanvas({ id: 'b', nodeCount: 5, title: 'A' }),
      makeCanvas({ id: 'c', nodeCount: 5, title: 'B', updatedAt: '2026-01-02T00:00:00.000Z' }),
    ]
    const result = filterAndSortCanvases(input, { keyword: '', sort: 'nodes' })
    expect(result.map((canvas) => canvas.id)).toEqual(['c', 'b', 'a'])
  })
})

describe('filterAndSortCanvases 不变量', () => {
  test('不修改入参数组与入参对象', () => {
    const input = [
      makeCanvas({ id: 'a', title: 'Alpha', nodeCount: 3 }),
      makeCanvas({ id: 'b', title: 'Beta', nodeCount: 1 }),
    ]
    const snapshot = input.map((canvas) => ({ ...canvas }))
    filterAndSortCanvases(input, { keyword: '', sort: 'nodes' })
    expect(input).toEqual(snapshot)
  })

  test('返回新数组；同输入排序结果可重复', () => {
    const input = [
      makeCanvas({ id: 'a', title: 'Alpha', nodeCount: 3 }),
      makeCanvas({ id: 'b', title: 'Beta', nodeCount: 1 }),
    ]
    const first = filterAndSortCanvases(input, { keyword: '', sort: 'updated' })
    const second = filterAndSortCanvases(input, { keyword: '', sort: 'updated' })
    expect(first).not.toBe(input)
    expect(first.map((canvas) => canvas.id)).toEqual(second.map((canvas) => canvas.id))
  })
})

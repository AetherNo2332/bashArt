import { describe, expect, test } from 'bun:test'
import { makeTask } from './fixtures'
import {
  distinctCanvases,
  distinctModels,
  filterTasks,
  groupTasks,
  matchesFilter,
  matchesKeyword,
} from './filters'
import { emptyFilters } from './types'

describe('关键词与条件筛选', () => {
  test('关键词命中标题 / 模型 / 画布名 / 提示词 / ID，大小写不敏感', () => {
    const task = makeTask({
      title: 'Portrait',
      modelName: 'Flux',
      canvasName: 'Campaign',
      prompt: 'sunset',
      id: 'task-77',
    })
    expect(matchesKeyword(task, 'portrait')).toBe(true)
    expect(matchesKeyword(task, 'FLUX')).toBe(true)
    expect(matchesKeyword(task, 'campaign')).toBe(true)
    expect(matchesKeyword(task, 'sunset')).toBe(true)
    expect(matchesKeyword(task, '77')).toBe(true)
    expect(matchesKeyword(task, 'shadow')).toBe(false)
    expect(matchesKeyword(task, '   ')).toBe(true)
  })

  test('画布 / 类型 / 模型条件同时满足才保留', () => {
    const task = makeTask({ canvasId: 'c1', kind: 'image', modelId: 'm1' })
    expect(matchesFilter(task, { ...emptyFilters(), canvasId: 'c1' })).toBe(true)
    expect(matchesFilter(task, { ...emptyFilters(), canvasId: 'c2' })).toBe(false)
    expect(matchesFilter(task, { ...emptyFilters(), kind: 'video' })).toBe(false)
    expect(matchesFilter(task, { ...emptyFilters(), modelId: 'm2' })).toBe(false)
  })

  test('filterTasks：进行中优先，其余按更新时间倒序', () => {
    const older = makeTask({ status: 'succeeded', updatedAt: 1_600_000_000_000 })
    const active = makeTask({ status: 'running', id: 'task-running', updatedAt: 1_650_000_000_000 })
    const newer = makeTask({ status: 'succeeded', id: 'task-newer', updatedAt: 1_700_000_000_000 })
    const sorted = filterTasks([older, active, newer], emptyFilters())
    expect(sorted.map((item) => item.id)).toEqual(['task-running', 'task-newer', 'task-succeeded'])
  })
})

describe('按画布分组', () => {
  test('groupByCanvas=true 按画布分组，组内排序沿用筛选口径', () => {
    const items = [
      makeTask({ id: 'a', canvasId: 'c1', canvasName: 'Canvas A', status: 'succeeded' }),
      makeTask({ id: 'b', canvasId: 'c2', canvasName: 'Canvas B', status: 'running' }),
      makeTask({ id: 'c', canvasId: 'c1', canvasName: 'Canvas A', status: 'failed' }),
    ]
    const groups = groupTasks(items, { ...emptyFilters(), groupByCanvas: true })
    const [first, second] = groups
    expect(groups).toHaveLength(2)
    expect(first?.canvasId).toBe('c2')
    expect(first?.counts.active).toBe(1)
    expect(second?.canvasId).toBe('c1')
    expect(second?.counts.failed).toBe(1)
    expect(second?.counts.succeeded).toBe(1)
  })

  test('groupByCanvas=false 退化为单组', () => {
    const items = [makeTask({ id: 'a', canvasId: 'c1' }), makeTask({ id: 'b', canvasId: 'c2' })]
    const groups = groupTasks(items, { ...emptyFilters(), groupByCanvas: false })
    expect(groups).toHaveLength(1)
    expect(groups[0]?.items).toHaveLength(2)
  })

  test('去重派生画布 / 模型候选', () => {
    const items = [
      makeTask({ canvasId: 'c1', canvasName: 'A', modelId: 'm1', modelName: 'M1' }),
      makeTask({ canvasId: 'c1', canvasName: 'A', modelId: 'm2', modelName: 'M2' }),
      makeTask({ canvasId: 'c2', canvasName: 'B', modelId: 'm1', modelName: 'M1' }),
    ]
    expect(distinctCanvases(items)).toEqual([
      { id: 'c1', name: 'A' },
      { id: 'c2', name: 'B' },
    ])
    expect(distinctModels(items)).toEqual([
      { id: 'm1', name: 'M1' },
      { id: 'm2', name: 'M2' },
    ])
  })
})

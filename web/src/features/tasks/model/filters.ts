import { classifyStatus, isActive } from './status'
import type {
  CanvasOption,
  ModelOption,
  TaskFilters,
  TaskGroup,
  TaskGroupCounts,
  TaskItem,
} from './types'

/**
 * 关键词本地匹配（显式降级：后端任务列表没有 keyword 查询参数）。
 * 只对当前已加载页的任务做大小写不敏感包含匹配，命中真实读面字段与派生标题，
 * 不声称服务端检索，也不改变服务端总数。
 */
export function matchesKeyword(task: TaskItem, keyword: string): boolean {
  const query = keyword.trim().toLowerCase()
  if (query === '') return true
  const haystack = [
    task.title,
    task.operation ?? '',
    task.businessRef ?? '',
    task.type,
    task.capability,
    task.consumerKind,
    task.targetKind,
    task.targetId,
    task.modelId,
    task.modelKey,
    task.modelName,
    task.canvasId,
    task.canvasName,
    task.prompt,
    task.id,
  ]
    .join(' ')
    .toLowerCase()
  return haystack.includes(query)
}

export function matchesFilter(task: TaskItem, filters: TaskFilters): boolean {
  if (filters.canvasId !== null && task.canvasId !== filters.canvasId) return false
  if (filters.kind !== null && task.kind !== filters.kind) return false
  if (filters.modelId !== null && task.modelId !== filters.modelId) return false
  if (!matchesKeyword(task, filters.keyword)) return false
  return true
}

/** 页内排序：进行中优先，其余按更新时间倒序（服务端分页顺序仍由后端决定）。 */
function sortByRecency(items: TaskItem[]): TaskItem[] {
  return [...items].sort((a, b) => {
    const activeDelta = Number(isActive(b.status)) - Number(isActive(a.status))
    if (activeDelta !== 0) return activeDelta
    return b.updatedAt - a.updatedAt
  })
}

function countsOf(items: TaskItem[]): TaskGroupCounts {
  const counts: TaskGroupCounts = {
    active: 0,
    succeeded: 0,
    failed: 0,
    cancelled: 0,
    total: items.length,
  }
  for (const item of items) {
    counts[classifyStatus(item.status)] += 1
  }
  return counts
}

function latestUpdated(items: TaskItem[]): number {
  return items.reduce((max, item) => Math.max(max, item.updatedAt), 0)
}

/** 应用筛选后按更新时间排序（仅当前页）。 */
export function filterTasks(items: readonly TaskItem[], filters: TaskFilters): TaskItem[] {
  return sortByRecency(items.filter((task) => matchesFilter(task, filters)))
}

/**
 * 按画布分组；`groupByCanvas=false` 时退化为单组（空 canvasId）。
 * 组序：含进行中任务的组在前，其余按组内最新更新时间倒序。
 */
export function groupTasks(items: readonly TaskItem[], filters: TaskFilters): TaskGroup[] {
  const matched = filterTasks(items, filters)
  if (!filters.groupByCanvas) {
    return [{ canvasId: '', canvasName: '', items: matched, counts: countsOf(matched) }]
  }

  const byCanvas = new Map<string, TaskItem[]>()
  for (const item of matched) {
    const bucket = byCanvas.get(item.canvasId) ?? []
    bucket.push(item)
    byCanvas.set(item.canvasId, bucket)
  }

  const groups: TaskGroup[] = [...byCanvas.entries()].map(([canvasId, bucket]) => ({
    canvasId,
    canvasName: bucket[0]?.canvasName ?? '',
    items: sortByRecency(bucket),
    counts: countsOf(bucket),
  }))

  return groups.sort((a, b) => {
    const aActive = a.counts.active > 0
    const bActive = b.counts.active > 0
    if (aActive !== bActive) return Number(bActive) - Number(aActive)
    return latestUpdated(b.items) - latestUpdated(a.items)
  })
}

/** 从已读任务去重派生画布候选（画布目录未接入或失败时的兜底选项）。 */
export function distinctCanvases(items: readonly TaskItem[]): CanvasOption[] {
  const seen = new Map<string, string>()
  for (const item of items) {
    if (item.canvasId === '' || seen.has(item.canvasId)) continue
    seen.set(item.canvasId, item.canvasName)
  }
  return [...seen.entries()].map(([id, name]) => ({ id, name }))
}

/** 从已读任务去重派生模型候选（模型目录未接入或失败时的兜底选项）。 */
export function distinctModels(items: readonly TaskItem[]): ModelOption[] {
  const seen = new Map<string, string>()
  for (const item of items) {
    if (item.modelId === '' || seen.has(item.modelId)) continue
    seen.set(item.modelId, item.modelName)
  }
  return [...seen.entries()].map(([id, name]) => ({ id, name }))
}

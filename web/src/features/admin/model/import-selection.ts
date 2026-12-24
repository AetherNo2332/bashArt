/**
 * 上游导入候选选择纯逻辑（无 IO、无 React、无译文）：
 * 候选搜索 / 按 capability 与 protocol 筛选、全选 / 取消当前可见 / 反选、
 * 已存在模型默认勾选语义、选中 → 提交候选列表、空候选 / 无匹配状态判定。
 *
 * 选择键是候选的 `modelKey`（与批次 1 既有语义一致）；已存在判定对候选键与渠道已有
 * modelKey / providerModelKey 双方做归一化后比较，不重复导入已存在模型。
 */

import type { UpstreamCandidateRow } from './axes/provider-probe'

/** 筛选器中的“不过滤”取值（与能力筛选一致）。 */
export const IMPORT_FILTER_ALL = 'all'

export interface ImportCandidateFilters {
  keyword: string
  capability: string
  protocol: string
}

export interface ImportFacetOptions {
  capabilities: string[]
  protocols: string[]
}

export type ImportCandidateStatus = 'no_candidates' | 'no_match' | 'ready'

export interface ImportSelectionSummary {
  selectedCount: number
  visibleCount: number
  selectedVisibleCount: number
  allVisibleSelected: boolean
  hasSelection: boolean
}

/** 上游模型标识归一：去 `models/` 前缀、忽略大小写与首尾空白。 */
export function normalizeFetchModelKey(value: string): string {
  return value.trim().replace(/^models\//, '').toLowerCase()
}

/** 上游候选按关键字过滤（兼容旧签名：按模型标识子串、大小写不敏感）。 */
export function filterImportModels(models: string[], keyword: string): string[] {
  const query = keyword.trim().toLowerCase()
  if (!query) return models
  return models.filter((name) => name.toLowerCase().includes(query))
}

/** 候选搜索 + 能力 / 协议筛选；任一条件为空或 `all` 即不过滤该维度。 */
export function filterImportCandidates(
  candidates: readonly UpstreamCandidateRow[],
  filters: ImportCandidateFilters,
): UpstreamCandidateRow[] {
  const query = filters.keyword.trim().toLowerCase()
  const capability = filters.capability.trim().toLowerCase()
  const protocol = filters.protocol.trim().toLowerCase()
  return candidates.filter((candidate) => {
    if (query) {
      const haystack = `${candidate.modelKey} ${candidate.displayName}`.toLowerCase()
      if (!haystack.includes(query)) return false
    }
    if (capability && capability !== IMPORT_FILTER_ALL && candidate.capability.toLowerCase() !== capability) {
      return false
    }
    if (protocol && protocol !== IMPORT_FILTER_ALL && candidate.protocol.toLowerCase() !== protocol) {
      return false
    }
    return true
  })
}

/** 从候选派生可筛选的 capability / protocol 选项（去重、空值忽略、稳定排序）。 */
export function importFacetOptions(candidates: readonly UpstreamCandidateRow[]): ImportFacetOptions {
  const capabilities = new Set<string>()
  const protocols = new Set<string>()
  for (const candidate of candidates) {
    const capability = candidate.capability.trim()
    const protocol = candidate.protocol.trim()
    if (capability) capabilities.add(capability)
    if (protocol) protocols.add(protocol)
  }
  const sortValues = (values: Set<string>) =>
    Array.from(values).sort((left, right) => {
      const a = left.toLowerCase()
      const b = right.toLowerCase()
      if (a !== b) return a < b ? -1 : 1
      return left < right ? -1 : left > right ? 1 : 0
    })
  return { capabilities: sortValues(capabilities), protocols: sortValues(protocols) }
}

/** 渠道已有模型键集合（modelKey 与 providerModelKey 一并归一）。 */
export function existingImportKeys(existingKeys: readonly string[]): Set<string> {
  return new Set(existingKeys.map(normalizeFetchModelKey))
}

/** 候选是否已存在于当前渠道（归一化后比较）。 */
export function isExistingImportModel(
  candidate: UpstreamCandidateRow,
  existing: ReadonlySet<string>,
): boolean {
  return existing.has(normalizeFetchModelKey(candidate.modelKey))
}

/** 初始默认勾选：只勾选已存在模型，新模型由管理员主动勾选（批次 1 语义保持）。 */
export function selectExistingImportModels(models: string[], existingKeys: string[]): string[] {
  const existing = existingImportKeys(existingKeys)
  return models.filter((name) => existing.has(normalizeFetchModelKey(name)))
}

/** 候选初始勾选键列表（按候选顺序，忽略重复候选键）。 */
export function initialImportSelection(
  candidates: readonly UpstreamCandidateRow[],
  existingKeys: readonly string[],
): string[] {
  const existing = existingImportKeys(existingKeys)
  const selected: string[] = []
  const seen = new Set<string>()
  for (const candidate of candidates) {
    if (!existing.has(normalizeFetchModelKey(candidate.modelKey))) continue
    if (seen.has(candidate.modelKey)) continue
    seen.add(candidate.modelKey)
    selected.push(candidate.modelKey)
  }
  return selected
}

/** 全选当前可见：并入可见集合，保留筛选外已勾选项。 */
export function selectVisibleModels(current: readonly string[], visible: readonly string[]): string[] {
  return Array.from(new Set([...current, ...visible]))
}

/** 取消当前可见：只移除可见集合里的勾选，筛选外已勾选项保留。 */
export function deselectVisibleModels(current: readonly string[], visible: readonly string[]): string[] {
  const hidden = new Set(visible)
  return current.filter((name) => !hidden.has(name))
}

/** 反选当前可见：可见集合内已选则取消、未选则选中；筛选外已勾选项保留。 */
export function invertVisibleSelection(current: readonly string[], visible: readonly string[]): string[] {
  const next = new Set(current)
  for (const key of visible) {
    if (next.has(key)) next.delete(key)
    else next.add(key)
  }
  return Array.from(next)
}

/** 空态判定：无候选（上游返回空）优先于无匹配（筛选后为空）。 */
export function importCandidateStatus(
  candidates: readonly UpstreamCandidateRow[],
  visible: readonly UpstreamCandidateRow[],
): ImportCandidateStatus {
  if (candidates.length === 0) return 'no_candidates'
  if (visible.length === 0) return 'no_match'
  return 'ready'
}

/** 选中 → 提交列表：只回传选中的候选（保持候选原顺序，未知键忽略，不重复）。 */
export function selectedImportCandidates(
  candidates: readonly UpstreamCandidateRow[],
  selectedKeys: readonly string[],
): UpstreamCandidateRow[] {
  const selected = new Set(selectedKeys)
  const result: UpstreamCandidateRow[] = []
  const seen = new Set<string>()
  for (const candidate of candidates) {
    if (!selected.has(candidate.modelKey)) continue
    if (seen.has(candidate.modelKey)) continue
    seen.add(candidate.modelKey)
    result.push(candidate)
  }
  return result
}

/** 选中摘要：总数、可见数、可见已选数、是否已全选当前可见、是否空选择。 */
export function importSelectionSummary(
  visibleKeys: readonly string[],
  selectedKeys: readonly string[],
): ImportSelectionSummary {
  const selected = new Set(selectedKeys)
  const seenVisible = new Set<string>()
  let selectedVisibleCount = 0
  for (const key of visibleKeys) {
    if (seenVisible.has(key)) continue
    seenVisible.add(key)
    if (selected.has(key)) selectedVisibleCount += 1
  }
  return {
    selectedCount: selected.size,
    visibleCount: seenVisible.size,
    selectedVisibleCount,
    allVisibleSelected: seenVisible.size > 0 && selectedVisibleCount === seenVisible.size,
    hasSelection: selected.size > 0,
  }
}

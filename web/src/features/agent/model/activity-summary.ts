import { toolCategory } from './tool-presentation'
import type { ReasoningEntry, ToolCallEntry, ToolCategory } from './types'

/**
 * 模型步骤与思维链统一活动摘要：纯投影，不碰 React / i18n / 服务。
 *
 * - 进行态耗时锚点优先取 startedAt，缺省回退正向 createdAt；无有效时间戳返回 null（不伪造秒数）。
 * - 完成态耗时仅在 startedAt 与 completedAt 同时合法且 completedAt >= startedAt 时返回，绝不猜测。
 * - 工具动作摘要按首次出现的 ToolCategory 去重保序，文案仍复用 CATEGORY_KEY（单一真源）。
 */

export interface ActivityTimingInput {
  startedAt?: number
  completedAt?: number
  createdAt?: number
  streaming?: boolean
}

export interface ActivityBlockInput extends ActivityTimingInput {
  reasoning: readonly ReasoningEntry[]
  toolCalls: readonly ToolCallEntry[]
}

export type ActivityDurationParts =
  | { unit: 'seconds'; seconds: number }
  | { unit: 'minutes'; minutes: number; seconds: number }

function isValidTimestamp(value: number | undefined): value is number {
  return typeof value === 'number' && Number.isFinite(value) && value > 0
}

/** 取进行态计时起点：startedAt 优先，其次正向 createdAt。 */
export function resolveActivityAnchor(input: ActivityTimingInput): number | undefined {
  if (isValidTimestamp(input.startedAt)) return input.startedAt
  if (isValidTimestamp(input.createdAt)) return input.createdAt
  return undefined
}

/** 是否存在可展示的实测总耗时（必须同时具备合法 startedAt 与 completedAt）。 */
export function hasMeasuredActivityDuration(input: Pick<ActivityTimingInput, 'startedAt' | 'completedAt'>): boolean {
  return (
    isValidTimestamp(input.startedAt) &&
    isValidTimestamp(input.completedAt) &&
    input.completedAt >= input.startedAt
  )
}

/** 计算当前应展示的耗时毫秒数；缺少可信时间戳时返回 null。 */
export function resolveActivityDurationMs(input: ActivityTimingInput, nowMs: number): number | null {
  if (input.streaming === true) {
    const anchor = resolveActivityAnchor(input)
    if (anchor === undefined || !Number.isFinite(nowMs)) return null
    return Math.max(0, nowMs - anchor)
  }
  if (!hasMeasuredActivityDuration(input)) return null
  return input.completedAt! - input.startedAt!
}

/** 毫秒转秒 / 分秒结构；具体文案与占位符交给 UI 层 i18n。 */
export function formatDurationParts(durationMs: number): ActivityDurationParts {
  const totalSeconds = Math.max(0, Math.floor(durationMs / 1000))
  if (totalSeconds < 60) {
    return { unit: 'seconds', seconds: totalSeconds }
  }
  return {
    unit: 'minutes',
    minutes: Math.floor(totalSeconds / 60),
    seconds: totalSeconds % 60,
  }
}

/** 工具调用类别聚合（保序去重）。 */
export function summarizeToolCategories(tools: readonly ToolCallEntry[]): readonly ToolCategory[] {
  const seen = new Set<ToolCategory>()
  const categories: ToolCategory[] = []
  for (const tool of tools) {
    const category = toolCategory(tool)
    if (seen.has(category)) continue
    seen.add(category)
    categories.push(category)
  }
  return categories
}

/** 是否包含失败或被拒绝的步骤。 */
export function hasActivityFailure(tools: readonly ToolCallEntry[]): boolean {
  return tools.some((tool) => tool.status === 'failed' || tool.status === 'rejected')
}

/** 取最新一条非空工具摘要（用于进行态或折叠态单行提示）。 */
export function latestToolSummary(tools: readonly ToolCallEntry[]): string {
  for (let i = tools.length - 1; i >= 0; i -= 1) {
    const tool = tools[i]
    if (!tool) continue
    const summary = (tool.summary ?? '').trim()
    if (summary !== '') return summary
    const name = tool.toolName.trim()
    if (name !== '') return name
  }
  return ''
}

/** 只要仍在流式、包含思维链/工具记录或具备实测耗时，就展示统一活动块。 */
export function shouldShowActivityBlock(input: ActivityBlockInput): boolean {
  return (
    input.streaming === true ||
    input.reasoning.length > 0 ||
    input.toolCalls.length > 0 ||
    hasMeasuredActivityDuration(input)
  )
}

/**
 * 折叠态判定：
 * - 无可展开详情时永远返回 false（不渲染空折叠框或无用箭头）；
 * - 用户已显式操作（manualExpanded !== null）时优先听用户的；
 * - 默认规则：进行态展开、完成态折叠。
 */
export function resolveActivityExpanded(
  live: boolean,
  hasDetails: boolean,
  manualExpanded: boolean | null,
): boolean {
  if (!hasDetails) return false
  if (manualExpanded !== null) return manualExpanded
  return live
}

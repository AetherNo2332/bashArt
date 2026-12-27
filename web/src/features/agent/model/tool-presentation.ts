import type { SkillSummary, ToolCallEntry, ToolCategory } from './types'

/**
 * 工具卡片呈现投影：类别 / 状态文案映射，纯函数。
 * 文案 key 在 ui 层经 `t()` 取值；本文件不引入 React 与 i18n。
 */

const CATEGORY_BY_NAME: ReadonlyArray<readonly [RegExp, ToolCategory]> = [
  [/^skill\.file\.read$/, 'skillRead'],
  [/^skill\.file\.list$/, 'skillList'],
  [/^workbench\.generation\.models$/, 'models'],
  [/^workbench\.generation\.quote$/, 'quote'],
  [/^workbench\.generation\.status$/, 'progress'],
  [/^workbench\.image\.generate$/, 'imageGeneration'],
  [/^workbench\.video\.generate$/, 'videoGeneration'],
  [/vision|image|picture|photo|screenshot|node_image/i, 'vision'],
  [/read|list|state|search|list_nodes|get_state/i, 'read'],
  [/note|memory|info|describe|summary/i, 'info'],
  [/create|add|insert|new_node|generate_media/i, 'create'],
  [/update|edit|operate|connect|delete|arrange|bind|reorder|replace/i, 'operate'],
]

/** 推断工具类别；`call.category` 显式声明优先。未知回落 other。 */
export function toolCategory(call: ToolCallEntry): ToolCategory {
  if (call.category) return call.category
  for (const [pattern, category] of CATEGORY_BY_NAME) {
    if (pattern.test(call.toolName)) return category
  }
  return 'other'
}

export const CATEGORY_KEY: Record<ToolCategory, string> = {
  skillRead: 'agent.activity.skillRead',
  skillList: 'agent.activity.skillList',
  models: 'agent.activity.models',
  quote: 'agent.activity.quote',
  progress: 'agent.activity.progress',
  imageGeneration: 'agent.mediaTask.image',
  videoGeneration: 'agent.mediaTask.video',
  read: 'agent.message.tool.category.read',
  info: 'agent.message.tool.category.info',
  vision: 'agent.message.tool.category.vision',
  create: 'agent.message.tool.category.create',
  operate: 'agent.message.tool.category.operate',
  other: 'agent.message.tool.category.other',
}

export type ToolStatus = ToolCallEntry['status']

export const STATUS_KEY: Record<ToolStatus, string> = {
  running: 'agent.message.tool.running',
  done: 'agent.message.tool.done',
  failed: 'agent.message.tool.failed',
  noop: 'agent.message.tool.status.noop',
  rejected: 'agent.message.tool.status.rejected',
  pending: 'agent.message.tool.status.pending',
}

/** 状态语义色 tone（与 shared/ui Tag 的 tone 对齐）。 */
export const STATUS_TONE: Record<ToolStatus, 'success' | 'danger' | 'warning' | 'info' | 'default'> = {
  running: 'info',
  done: 'success',
  failed: 'danger',
  noop: 'warning',
  rejected: 'danger',
  pending: 'default',
}

/** 错误详情折叠阈值：超过该长度收进 `<details>`。 */
export const ERROR_DETAIL_LIMIT = 180

/** Tool payloads stay in the trace. Only verified display fields reach the activity list. */
export function workbenchDetail(call: ToolCallEntry) {
  if (!call.summary || call.status !== 'done') return
  try {
    const row = JSON.parse(call.summary)
    if (!row || typeof row !== 'object') return
    switch (call.toolName) {
      case 'workbench.generation.models':
        if (row.models && typeof row.models === 'object') return { kind: 'count', value: Object.keys(row.models).length } as const
        break
      case 'workbench.generation.quote':
        if (Number.isSafeInteger(row.amount_microcredits) && row.amount_microcredits > 0) return { kind: 'price', value: Number(row.amount_microcredits) } as const
        break
      case 'workbench.generation.status':
        if (typeof row.progress === 'number' && row.progress >= 0 && row.progress <= 100) return { kind: 'progress', value: row.progress } as const
    }
  } catch {
    // Historical text-only summaries still show the localized operation and status.
  }
}

export function hasToolPresentation(call: ToolCallEntry): boolean {
  return call.toolName.startsWith('workbench.') || call.toolName === 'skill.file.read' || call.toolName === 'skill.file.list'
}

/** 技能回执包含文件正文与版本信息。只投影可见的名称、相对路径和目录计数。 */
export function skillDetail(call: ToolCallEntry, skills: readonly SkillSummary[] = []) {
  if (call.status !== 'done' || !call.summary) return
  try {
    const row = JSON.parse(call.summary)
    if (!row || typeof row.skill_id !== 'string') return
    const label = skills.find(skill => skill.id === row.skill_id)?.label.trim()
    const name = label && label !== row.skill_id ? label : ''
    if (call.toolName === 'skill.file.list') {
      return {
        target: [name, typeof row.prefix === 'string' && row.prefix].filter(Boolean).join(' / '),
        count: Number.isSafeInteger(row.total_files) && row.total_files >= 0 ? Number(row.total_files) : undefined,
      }
    }
    if (call.toolName !== 'skill.file.read' || typeof row.path !== 'string') return
    const path = row.path.trim()
    const entry = /^(?:.*\/)?([^/]+)\/SKILL\.md$/i.exec(path)
    const target = entry?.[1] || (/^SKILL\.md$/i.test(path) ? name || path : path)
    return { target, continuation: Number.isSafeInteger(row.offset) && row.offset > 0 }
  } catch {
    // 早期或截断的回执只展示动作与状态。
  }
}

export function skillFailureKey(call: ToolCallEntry) {
  if (call.status !== 'failed') return
  const error = call.error ?? call.summary ?? ''
  if (error.includes('budget exhausted')) return 'agent.activity.skillLimit'
  if (error.includes('not found;')) return 'agent.activity.skillMissing'
}

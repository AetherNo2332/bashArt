import type {
  EcommerceDraft,
  EcommerceFlowMode,
  EcommerceFlowStepId,
  EcommerceOutput,
  EcommerceOutputStatus,
  EcommerceQuote,
  EcommerceReferenceItem,
  EcommerceReferenceRole,
  EcommerceRound,
  EcommerceUrlParams,
} from './types'
import {
  DIRECT_FLOW_STEPS,
  FLOW_STEPS,
  MAX_COUNT,
  MAX_TOTAL_REFERENCES,
  MIN_COUNT,
  PRODUCT_NAME_MAX_LENGTH,
  REFERENCE_ROLES,
} from './types'

/** 表单草稿未满足的提交条件（机器码，文案归 messages）。 */
export type DraftIssue =
  | 'sceneMissing'
  | 'productNameEmpty'
  | 'productNameTooLong'
  | 'modelMissing'

/** 画廊 / 轮次筛选口径。 */
export interface OutputFilter {
  status: EcommerceOutputStatus | 'all'
  keyword: string
}

export function emptyOutputFilter(): OutputFilter {
  return { status: 'all', keyword: '' }
}

/** 配置摘要行标识（确认弹窗 9 项）。 */
export type SummaryRowId =
  | 'scene'
  | 'references'
  | 'productName'
  | 'market'
  | 'language'
  | 'model'
  | 'ratio'
  | 'count'
  | 'creative'

export interface SummaryRow {
  id: SummaryRowId
  /** 派生原值（id / 数量 / 名称）；标签由 UI 结合目录解析。 */
  value: string
}

/** 初始参考素材表：八类角色均为空。 */
export function emptyReferences(): EcommerceReferenceItem[] {
  return REFERENCE_ROLES.map((role) => ({ role, refs: [] }))
}

/** 模特图数量（单独计数，用于模特开关与素材口径展示）。 */
export function modelReferenceCount(references: EcommerceReferenceItem[]): number {
  return references
    .filter((item) => item.role === 'model')
    .reduce((sum, item) => sum + item.refs.length, 0)
}

/** 参考素材总条数。 */
export function referenceTotal(references: EcommerceReferenceItem[]): number {
  return references.reduce((sum, item) => sum + item.refs.length, 0)
}

/** 当前可用素材槽位 = 总量上限 - 已添加素材总数。 */
export function referenceCapacity(references: EcommerceReferenceItem[]): number {
  return MAX_TOTAL_REFERENCES - referenceTotal(references)
}

/** 某角色是否还能添加素材；返回是否允许与剩余槽位。 */
export function canAddReference(
  references: EcommerceReferenceItem[],
  role: EcommerceReferenceRole,
): { allowed: boolean; remaining: number } {
  const remaining = referenceCapacity(references)
  const existing = references.find((item) => item.role === role)?.refs.length ?? 0
  return { allowed: existing < remaining, remaining }
}

/** 张数夹取：下限 MIN_COUNT，上限 MAX_COUNT；非法输入回退下限。 */
export function clampCount(value: number): number {
  if (!Number.isFinite(value)) return MIN_COUNT
  return Math.min(MAX_COUNT, Math.max(MIN_COUNT, Math.round(value)))
}

/** 商品名校验：返回错误码；null = 通过。 */
export function validateProductName(name: string): 'empty' | 'tooLong' | null {
  const trimmed = name.trim()
  if (trimmed === '') return 'empty'
  if (trimmed.length > PRODUCT_NAME_MAX_LENGTH) return 'tooLong'
  return null
}

/** 草稿提交条件检查（不含报价可用性；报价由 canSubmit 另行裁决）。 */
export function draftIssues(draft: EcommerceDraft): DraftIssue[] {
  const issues: DraftIssue[] = []
  if (draft.sceneId === null) issues.push('sceneMissing')
  const nameIssue = validateProductName(draft.productName)
  if (nameIssue === 'empty') issues.push('productNameEmpty')
  if (nameIssue === 'tooLong') issues.push('productNameTooLong')
  if (draft.modelId === null) issues.push('modelMissing')
  return issues
}

/** 是否可提交：表单条件齐备且报价已知。报价未知（B-03）时禁止提交，不造本地假成功链路。 */
export function canSubmit(draft: EcommerceDraft, quote: EcommerceQuote): boolean {
  return draftIssues(draft).length === 0 && quote.known
}

/** 派生确认弹窗 9 项配置摘要。 */
export function summaryRows(draft: EcommerceDraft): SummaryRow[] {
  const creative = [
    draft.creative.tone,
    draft.creative.fontStyle,
    draft.creative.colorRhythm,
    draft.creative.infoDensity,
    draft.creative.layout,
  ]
    .filter((value): value is string => value !== null)
    .join(', ')

  return [
    { id: 'scene', value: draft.sceneId ?? '' },
    { id: 'references', value: String(referenceTotal(draft.references)) },
    { id: 'productName', value: draft.productName.trim() },
    { id: 'market', value: draft.platformIds.join(', ') },
    { id: 'language', value: draft.languageId ?? '' },
    { id: 'model', value: draft.modelId ?? '' },
    {
      id: 'ratio',
      value: [draft.ratioId, draft.clarityId].filter((value): value is string => value !== null).join(' / '),
    },
    { id: 'count', value: String(draft.count) },
    { id: 'creative', value: creative },
  ]
}

/** 报价暂不可用占位（B-03）。 */
export function unavailableQuote(): EcommerceQuote {
  return { known: false, credits: null }
}

/** 画廊筛选：状态 + 关键词（匹配素材 id）。 */
export function filterRounds(rounds: EcommerceRound[], filter: OutputFilter): EcommerceRound[] {
  const keyword = filter.keyword.trim().toLowerCase()
  return rounds
    .map((round) => ({
      ...round,
      outputs: round.outputs.filter((output) => {
        if (filter.status !== 'all' && output.status !== filter.status) return false
        if (keyword === '') return true
        return output.id.toLowerCase().includes(keyword)
      }),
    }))
    .filter((round) => round.outputs.length > 0)
}

/** 各状态素材计数（用于筛选徽标）。 */
export function countOutputsByStatus(outputs: EcommerceOutput[]): Record<EcommerceOutputStatus, number> {
  const counts: Record<EcommerceOutputStatus, number> = {
    queued: 0,
    running: 0,
    succeeded: 0,
    cancelled: 0,
    failed: 0,
  }
  for (const output of outputs) counts[output.status] += 1
  return counts
}

/** 状态 → 展示色调（与 Tag tone 对齐；neutral 走 default）。 */
export type OutputTone = 'default' | 'success' | 'warning' | 'danger' | 'info'

export function outputStatusTone(status: EcommerceOutputStatus): OutputTone {
  switch (status) {
    case 'queued':
      return 'info'
    case 'running':
      return 'warning'
    case 'succeeded':
      return 'success'
    case 'cancelled':
      return 'default'
    case 'failed':
      return 'danger'
  }
}

/** 流程步骤清单（AI 策划流 / 直出模式）。 */
export function flowSteps(mode: EcommerceFlowMode): readonly EcommerceFlowStepId[] {
  return mode === 'ai' ? FLOW_STEPS : DIRECT_FLOW_STEPS
}

/** 空 URL 入参占位。 */
export function emptyUrlParams(): EcommerceUrlParams {
  return {
    projectId: null,
    focus: null,
    canvasId: null,
    agentNodeId: null,
    referenceIds: [],
    imageModel: null,
    newProject: false,
  }
}

/**
 * 从 location search 解析外部入参（纯函数；feature 内不读 window.location / router，
 * 由 app 路由解析后经 `initialUrlParams` 注入）。
 * 支持 `project / focus / canvas / agentNode / reference[] / imageModel / new`。
 */
export function parseEcommerceUrlParams(search: string): EcommerceUrlParams {
  const params = new URLSearchParams(search)
  return {
    projectId: params.get('project'),
    focus: params.get('focus'),
    canvasId: params.get('canvas'),
    agentNodeId: params.get('agentNode'),
    referenceIds: params.getAll('reference'),
    imageModel: params.get('imageModel'),
    newProject: params.get('new') !== null,
  }
}

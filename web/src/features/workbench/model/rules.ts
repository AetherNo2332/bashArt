import type { MessageKey } from '@/i18n/index'
import type {
  WorkbenchBatchItem,
  WorkbenchBatchStatus,
  WorkbenchDraft,
  WorkbenchFailure,
  WorkbenchFailureReason,
  WorkbenchKind,
  WorkbenchQuote,
  WorkbenchScene,
  WorkbenchSlot,
  WorkbenchSlotKind,
  WorkbenchSlotRef,
} from './types'
import { MAX_COUNT, PROMPT_LIMIT, SLOT_DEFINITIONS } from './types'

/** 表单草稿未满足的提交条件（机器码，文案归 messages）。 */
export type DraftIssue = 'promptEmpty' | 'modelMissing' | 'specMissing' | 'slotInvalid'

/** 画廊状态筛选口径：`all` + 各终态 / 中间态。 */
export interface BatchFilter {
  status: WorkbenchBatchStatus | 'all'
  keyword: string
}

export function emptyBatchFilter(): BatchFilter {
  return { status: 'all', keyword: '' }
}

/** 按壳数量上限夹取：下限 1，上限 MAX_COUNT[kind]；非法输入回退 1。 */
export function clampCount(kind: WorkbenchKind, value: number): number {
  if (!Number.isFinite(value)) return 1
  const max = MAX_COUNT[kind]
  return Math.min(max, Math.max(1, Math.round(value)))
}

/** 画面描述剩余可写字数（不低于 0）。 */
export function promptRemaining(kind: WorkbenchKind, prompt: string): number {
  return Math.max(0, PROMPT_LIMIT[kind] - prompt.length)
}

/** 初始槽位表：首帧 / 尾帧 / 参考，均未必填。 */
export function emptySlots(kind: WorkbenchKind): WorkbenchSlot[] {
  void kind
  return SLOT_DEFINITIONS.map((slot) => ({ kind: slot.kind, required: slot.required, refs: [] }))
}

/**
 * 槽位校验：返回不合法的槽位 kind 列表。
 * 规则：必填槽必须有引用；首帧 / 尾帧各只能挂一个引用；参考槽可多选。
 */
export function validateSlots(slots: WorkbenchSlot[]): WorkbenchSlotKind[] {
  const invalid: WorkbenchSlotKind[] = []
  for (const slot of slots) {
    if (slot.required && slot.refs.length === 0) {
      invalid.push(slot.kind)
      continue
    }
    if (slot.kind !== 'reference' && slot.refs.length > 1) {
      invalid.push(slot.kind)
    }
  }
  return invalid
}

/** 草稿提交条件检查（不含报价可用性；报价由 canSubmit 另行裁决）。 */
export function draftIssues(draft: WorkbenchDraft): DraftIssue[] {
  const issues: DraftIssue[] = []
  if (draft.prompt.trim() === '') issues.push('promptEmpty')
  if (draft.modelId === null) issues.push('modelMissing')
  if (draft.specId === null) issues.push('specMissing')
  if (validateSlots(draft.slots).length > 0) issues.push('slotInvalid')
  return issues
}

/**
 * 是否可提交：表单条件齐备且报价已知。
 * 报价未知（B-03 模型能力目录未接）时禁止提交，不造本地假成功链路。
 */
export function canSubmit(draft: WorkbenchDraft, quote: WorkbenchQuote): boolean {
  return draftIssues(draft).length === 0 && quote.known
}

/** @ 引用候选：按标签子串匹配（大小写不敏感），空查询返回全部。 */
export function mentionMatches(query: string, refs: WorkbenchSlotRef[]): WorkbenchSlotRef[] {
  const normalized = query.trim().toLowerCase()
  if (normalized === '') return refs
  return refs.filter((ref) => ref.label.toLowerCase().includes(normalized))
}

/** 插入 prompt 的 @ 引用记号（resourceId 归一标识，不回传裸 URL）。 */
export function mentionToken(ref: WorkbenchSlotRef): string {
  return `@${ref.resourceId}`
}

/** 画廊筛选：状态 + 关键词（匹配 prompt / 模型 / 规格标题）。 */
export function filterBatches(batches: WorkbenchBatchItem[], filter: BatchFilter): WorkbenchBatchItem[] {
  const keyword = filter.keyword.trim().toLowerCase()
  return batches.filter((batch) => {
    if (filter.status !== 'all' && batch.status !== filter.status) return false
    if (keyword === '') return true
    return [batch.prompt, batch.modelId, batch.specId].some((field) =>
      field.toLowerCase().includes(keyword),
    )
  })
}

/** 各状态计数（用于筛选徽标）。 */
export function countByStatus(batches: WorkbenchBatchItem[]): Record<WorkbenchBatchStatus, number> {
  const counts: Record<WorkbenchBatchStatus, number> = {
    queued: 0,
    running: 0,
    succeeded: 0,
    cancelled: 0,
    failed: 0,
  }
  for (const batch of batches) counts[batch.status] += 1
  return counts
}

/** 场景库筛选：分类 + 关键词（标题 / 描述）。 */
export function filterScenes(
  scenes: WorkbenchScene[],
  criteria: { categoryId: string | null; keyword: string },
): WorkbenchScene[] {
  const keyword = criteria.keyword.trim().toLowerCase()
  return scenes.filter((scene) => {
    if (criteria.categoryId !== null && scene.categoryId !== criteria.categoryId) return false
    if (keyword === '') return true
    return [scene.title, scene.description].some((field) => field.toLowerCase().includes(keyword))
  })
}

/** 报价暂不可用占位（B-03）。 */
export function unavailableQuote(): WorkbenchQuote {
  return { known: false, credits: null }
}

/** 失败 reason → messages key（展示文案由视图经 t() 取；此处只做声明映射，不在模块级翻译）。 */
const FAILURE_MESSAGE_KEYS: Readonly<Record<WorkbenchFailureReason, MessageKey>> = {
  unavailable: 'workbench.error.unavailable',
  validation: 'workbench.error.validation',
  conflict: 'workbench.error.conflict',
  not_found: 'workbench.error.not_found',
  unknown: 'workbench.error.unknown',
}

export function failureReasonKey(reason: WorkbenchFailureReason): MessageKey {
  return FAILURE_MESSAGE_KEYS[reason]
}

/** 把端口抛出的未知错误归类为分类化失败；不可识别一律 `unknown`，原始文案可选保留。 */
export function classifyPortFailure(reason: unknown): WorkbenchFailure {
  return {
    reason: 'unknown',
    message: reason instanceof Error ? reason.message : null,
  }
}

/** 状态 → 展示色调（与 Tag tone 对齐；neutral 走 default）。 */
export type BatchTone = 'default' | 'success' | 'warning' | 'danger' | 'info'

export function batchStatusTone(status: WorkbenchBatchStatus): BatchTone {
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

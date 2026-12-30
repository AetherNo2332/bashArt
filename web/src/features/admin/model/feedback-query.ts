/**
 * 反馈收件箱的筛选 / 分页语义与枚举文案（域内自有枚举表，唯一 owner）。
 *
 * 判据（AGENTS.md §7.10 第 7、8 条）：kind / status 是 feedback 能力包自己的分类词表，
 * 另一产地是后端 Go 常量而非跨端生成的同一份形状，故按「域内自有枚举表」处理——
 * 只允许这一份 key→文案映射，`ui/` 与 `hooks/` 不得再各留一份。
 * 后端对未知取值回 400，因此这里的选项只用于下发合法筛选，不承担校验。
 */

import type { MessageKey } from '@/i18n'
import type { AdminFeedbackQuery } from './types'

/** 后端默认页大小（`api.DefaultPageSize`）。 */
export const FEEDBACK_PAGE_SIZE = 20

/** 标签语义色（与共享 Tag 的配色口径一致；model 层不 import ui，故在此声明取值）。 */
export type FeedbackTagTone = 'default' | 'success' | 'warning' | 'danger' | 'info'

/** 一个枚举项的单一 owner 记录：下发值 + 文案 key + 徽章色。 */
export interface FeedbackTagOption {
  value: string
  labelKey: MessageKey
  tone: FeedbackTagTone
}

/** 状态词表（filter 下拉与行内徽章共用这一份）。 */
export const FEEDBACK_STATUS_OPTIONS: readonly FeedbackTagOption[] = [
  { value: 'pending', labelKey: 'admin.feedback.status.pending', tone: 'warning' },
  { value: 'processing', labelKey: 'admin.feedback.status.processing', tone: 'info' },
  { value: 'resolved', labelKey: 'admin.feedback.status.resolved', tone: 'success' },
  { value: 'closed', labelKey: 'admin.feedback.status.closed', tone: 'default' },
]

/** 类型词表（filter 下拉与行内徽章共用这一份）。 */
export const FEEDBACK_KIND_OPTIONS: readonly FeedbackTagOption[] = [
  { value: 'bug', labelKey: 'admin.feedback.kind.bug', tone: 'danger' },
  { value: 'feature', labelKey: 'admin.feedback.kind.feature', tone: 'info' },
  { value: 'improvement', labelKey: 'admin.feedback.kind.improvement', tone: 'default' },
  { value: 'other', labelKey: 'admin.feedback.kind.other', tone: 'default' },
]

/** 状态 → 词表项；后端出现词表外取值时返回 null，由调用方原样展示取值（不臆造文案）。 */
export function feedbackStatusOption(status: string): FeedbackTagOption | null {
  return FEEDBACK_STATUS_OPTIONS.find((option) => option.value === status) ?? null
}

/** 类型 → 词表项；词表外取值返回 null（原样展示）。 */
export function feedbackKindOption(kind: string): FeedbackTagOption | null {
  return FEEDBACK_KIND_OPTIONS.find((option) => option.value === kind) ?? null
}

/** 初始查询：第一页、无筛选。 */
export function emptyFeedbackQuery(page = 1): AdminFeedbackQuery {
  return { page, pageSize: FEEDBACK_PAGE_SIZE, status: null, kind: null, keyword: null }
}

/** 把筛选下拉的原始值（'' = 全部）归一为 query 字段。 */
export function filterValue(value: string): string | null {
  return value === '' ? null : value
}

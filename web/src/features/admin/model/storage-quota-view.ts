/**
 * 单用户存储概览的纯视图派生（N9）。
 *
 * 配额状态（超额 / 宽限 / 只读）由后端读路径派生，前端不重算；本模块只做
 * 剩余容量、占用比例与展示档位的纯求值，供面板头部卡片与状态文案消费。
 */

import type { AdminStorageOverviewView } from './types'

/**
 * 概览状态档位（渲染层按码取 i18n；判定优先级：只读 > 宽限过期 > 已超限 > 预警 > 正常；
 * 额度未知单列 `unknown`）。
 */
export type QuotaStateCode = 'unknown' | 'ok' | 'warn' | 'over_limit' | 'grace' | 'read_only'

/** 预警占用比例（纯展示口径：≥70% 提示；非后端判定阈值，后端只给超额 / 宽限 / 只读事实）。 */
const WARN_USAGE_PERCENT = 70

/** 概览状态视图。 */
export interface QuotaStateView {
  code: QuotaStateCode
  overLimit: boolean
  graceExpired: boolean
  readOnly: boolean
  /** 占用百分比 0–100；额度未知时为 0。 */
  percent: number
  /** 剩余可用字节；额度未知时为 0。 */
  remainingBytes: number
}

/** 占用百分比 0–100；额度未知（≤0）返回 0，避免 aria-valuenow=0 误导由调用方另判。 */
function usagePercent(usedBytes: number, effectiveBytes: number): number {
  if (!Number.isFinite(usedBytes) || !Number.isFinite(effectiveBytes) || effectiveBytes <= 0) return 0
  return Math.min(100, Math.max(0, Math.round((usedBytes / effectiveBytes) * 100)))
}

/** 剩余可用字节：有效容量 - 已用，下限 0；后端口径未出负数时前端不再二次裁剪。 */
export function remainingBytes(view: AdminStorageOverviewView): number {
  const effective = Number.isFinite(view.effectiveBytes) ? view.effectiveBytes : 0
  const used = Number.isFinite(view.usedBytes) ? view.usedBytes : 0
  return Math.max(0, effective - used)
}

/** 概览状态档位（后端事实透传，不重算宽限 / 只读规则；缺省字段按未超额处理）。 */
export function quotaStateView(view: AdminStorageOverviewView): QuotaStateView {
  const overLimit = view.overLimit ?? false
  const graceExpired = view.graceExpired ?? false
  const readOnly = view.readOnly ?? false
  const known = Number.isFinite(view.effectiveBytes) && view.effectiveBytes > 0
  const percent = usagePercent(view.usedBytes, view.effectiveBytes)
  const base: Omit<QuotaStateView, 'code'> = {
    overLimit,
    graceExpired,
    readOnly,
    percent,
    remainingBytes: remainingBytes(view),
  }
  if (!known) return { ...base, code: 'unknown' }
  if (readOnly) return { ...base, code: 'read_only' }
  if (graceExpired) return { ...base, code: 'grace' }
  if (overLimit) return { ...base, code: 'over_limit' }
  if (percent >= WARN_USAGE_PERCENT) return { ...base, code: 'warn' }
  return { ...base, code: 'ok' }
}

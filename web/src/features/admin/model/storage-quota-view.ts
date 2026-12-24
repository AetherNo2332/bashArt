/**
 * 单用户存储概览的纯视图派生（N9）。
 *
 * 配额状态（超额 / 宽限 / 只读）由后端读路径派生，前端不重算；本模块只做
 * 剩余容量与状态档位的纯求值，供面板头部卡片与状态文案消费。
 */

import type { AdminStorageOverviewView } from './types'

/** 概览状态档位（渲染层按码取 i18n；判定优先级：只读 > 宽限过期 > 超额 > 正常）。 */
export type QuotaStateCode = 'ok' | 'over_limit' | 'grace' | 'read_only'

/** 概览状态视图。 */
export interface QuotaStateView {
  code: QuotaStateCode
  overLimit: boolean
  graceExpired: boolean
  readOnly: boolean
}

/** 剩余可用字节：有效容量 - 已用，下限 0；后端口径未出负数时前端不再二次裁剪。 */
export function remainingBytes(view: AdminStorageOverviewView): number {
  return Math.max(0, view.effectiveBytes - view.usedBytes)
}

/** 概览状态档位（后端事实透传，不重算宽限 / 只读规则；缺省字段按未超额处理）。 */
export function quotaStateView(view: AdminStorageOverviewView): QuotaStateView {
  const overLimit = view.overLimit ?? false
  const graceExpired = view.graceExpired ?? false
  const readOnly = view.readOnly ?? false
  if (readOnly) return { code: 'read_only', overLimit, graceExpired, readOnly: true }
  if (graceExpired) return { code: 'grace', overLimit, graceExpired: true, readOnly: false }
  if (overLimit) return { code: 'over_limit', overLimit: true, graceExpired: false, readOnly: false }
  return { code: 'ok', overLimit: false, graceExpired: false, readOnly: false }
}

/**
 * 对账明细结果词表（D-4）：枚举取值唯一真源＝payment 能力包生成物
 * `generated/contracts.ts` 导出的 `RESULT_KIND_OPERATIONS`；本模块只做文案 / 徽章色映射，
 * 不另立字符串清单（与调用日志操作枚举同一口径）。
 *
 * - 选项数组由生成物常量派生，新增 / 收敛词表只改后端声明；
 * - 后端出现词表外取值时 lookup 返回 null，由调用方原样展示取值，不臆造文案。
 */

import type { MessageKey } from '@/i18n'
import { RESULT_KIND_OPERATIONS, type ResultKind } from './payment-enums'

/** 标签语义色（与共享 Tag 的配色口径一致；model 层不 import ui，故在此声明取值）。 */
export type ReconciliationKindTone = 'default' | 'success' | 'warning' | 'danger' | 'info'

/** 一个结果项的单一 owner 记录：下发值 + 文案 key + 徽章色。 */
export interface ReconciliationKindOption {
  value: ResultKind
  labelKey: MessageKey
  tone: ReconciliationKindTone
}

/** 结果值 → 文案 key（词表闭合，生成物每个取值都必须在此登记）。 */
const KIND_LABEL_KEYS: Record<ResultKind, MessageKey> = {
  matched: 'admin.reconciliation.result.matched',
  missing_order: 'admin.reconciliation.result.missingOrder',
  missing_local: 'admin.reconciliation.result.missingLocal',
  missing_credit: 'admin.reconciliation.result.missingCredit',
  amount_mismatch: 'admin.reconciliation.result.amountMismatch',
  currency_mismatch: 'admin.reconciliation.result.currencyMismatch',
  trade_no_mismatch: 'admin.reconciliation.result.tradeNoMismatch',
  status_mismatch: 'admin.reconciliation.result.statusMismatch',
}

/** 结果值 → 徽章语义色。 */
const KIND_TONES: Record<ResultKind, ReconciliationKindTone> = {
  matched: 'success',
  missing_order: 'danger',
  missing_local: 'danger',
  missing_credit: 'danger',
  amount_mismatch: 'danger',
  currency_mismatch: 'warning',
  trade_no_mismatch: 'danger',
  status_mismatch: 'warning',
}

/** 结果词表：选项值由生成物 `RESULT_KIND_OPERATIONS` 派生，顺序与生成物一致。 */
export const RECONCILIATION_KIND_OPTIONS: readonly ReconciliationKindOption[] =
  RESULT_KIND_OPERATIONS.map((kind) => ({
    value: kind,
    labelKey: KIND_LABEL_KEYS[kind],
    tone: KIND_TONES[kind],
  }))

/** 结果值 → 词表项；词表外取值返回 null（原样展示）。 */
export function reconciliationKindOption(kind: string): ReconciliationKindOption | null {
  return RECONCILIATION_KIND_OPTIONS.find((option) => option.value === kind) ?? null
}

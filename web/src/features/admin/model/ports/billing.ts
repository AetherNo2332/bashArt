/**
 * 轴：账单、兑换码与手工调额。
 *
 * 归属：billing 能力包（账单订单、兑换码批次与码、手工调额）。
 *
 * 归属判定：账单订单与兑换码同属 billing 的账本事实；手工调额是唯一的余额写入口，与订单读轴分开但同属 billing 所有者。
 *
 * 可用性表达：列表读轴未接通时是空页回退；写轴返回分类化回执。
 *
 * 失败语义：写轴 AdminWriteResult；批量核对返回 BillingBulkResolveResult；建批次返回 RedeemBatchCreateResult。
 *
 * 待协同：列表读轴的真实实现不返回 null（失败即抛分类化错误）；这里保留 | null 是冻结装配层 billing-admin-ports.ts 以该形状声明所迫，收窄需与该文件同批处理。
 */

import type {
  AdminListPage,
  AdminRow,
  BillingBulkResolveResult,
  BillingResolveDraft,
  RedeemBatchCreateResult,
  RedeemBatchDraft,
} from '../types'
import type {
  AdminWriteResult,
} from './shared'

/** 账单、兑换码与手工调额轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface BillingPorts {
  listCreditOperations(): Promise<AdminListPage<AdminRow> | null>
  listRedemptionCodes(): Promise<AdminListPage<AdminRow> | null>
  listRedeemCodes(batchId: string): Promise<AdminListPage<AdminRow> | null>
  listBillingOrders(): Promise<AdminListPage<AdminRow> | null>
  disableRedemptionBatch(id: string, note?: string): Promise<AdminWriteResult>
  disableRedemptionCode(id: string, note?: string): Promise<AdminWriteResult>
  createRedeemBatch(draft: RedeemBatchDraft): Promise<RedeemBatchCreateResult>
  resolveBillingOrder(draft: BillingResolveDraft): Promise<AdminWriteResult>
  resolveBillingOrdersBatch(items: BillingResolveDraft[]): Promise<BillingBulkResolveResult>
  grantCredits(userId: string, amountMicrocredits: number, memo?: string): Promise<AdminWriteResult>
}

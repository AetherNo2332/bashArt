/**
 * 轴：账单、兑换码与手工调额。
 *
 * 归属：billing 能力包（账单订单、兑换码批次与码、手工调额）。
 *
 * 归属判定：账单订单与兑换码同属 billing 的账本事实；手工调额是唯一的余额写入口，与订单读轴分开但同属 billing 所有者。
 *
 * 可用性表达：列表读轴未接通时是空页回退，真实链路失败即抛分类化错误；写轴返回分类化回执。
 *
 * 失败语义：写轴 AdminWriteResult；批量核对返回 BillingBulkResolveResult；建批次返回 RedeemBatchCreateResult。
 *
 * 列表读轴收窄依据（2026-12-22）：两份实现都不返回 null——真实实现 app/adapters/billing-admin-ports.ts:78/95/112/130 恒返回 {rows,total,page}（billing 能力包读轴失败原样上抛，无 catch 转 null）；未接通回退 features/admin/api/unavailable-ports.ts:170/171/175/176 用 emptyPage 返回空页。原 | null 属类型偷懒，已收窄为非 null。
 */

import type {
  AdminBillingOrderQuery,
  AdminLedgerQuery,
  AdminListPage,
  AdminOrderMetrics,
  AdminOrderMetricsQuery,
  AdminRedeemBatchQuery,
  AdminRedeemCodeQuery,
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
  listCreditOperations(query?: AdminLedgerQuery): Promise<AdminListPage<AdminRow>>
  listRedemptionCodes(query?: AdminRedeemBatchQuery): Promise<AdminListPage<AdminRow>>
  listRedeemCodes(batchId: string, query?: AdminRedeemCodeQuery): Promise<AdminListPage<AdminRow>>
  listBillingOrders(query?: AdminBillingOrderQuery): Promise<AdminListPage<AdminRow>>
  disableRedemptionBatch(id: string, note?: string): Promise<AdminWriteResult>
  disableRedemptionCode(id: string, note?: string): Promise<AdminWriteResult>
  createRedeemBatch(draft: RedeemBatchDraft): Promise<RedeemBatchCreateResult>
  resolveBillingOrder(draft: BillingResolveDraft): Promise<AdminWriteResult>
  resolveBillingOrdersBatch(items: BillingResolveDraft[]): Promise<BillingBulkResolveResult>
  grantCredits(userId: string, amountMicrocredits: number, memo?: string): Promise<AdminWriteResult>
  getCreditPolicy(): Promise<{
    policy: {
      signupBonusMicrocredits: number
      checkinBonusMicrocredits: number
      enabled: boolean
      dailyCheckinEnabled: boolean
    }
    revision: number
  } | null>
  saveCreditPolicy(
    policy: {
      signupBonusMicrocredits: number
      checkinBonusMicrocredits: number
      enabled: boolean
      dailyCheckinEnabled: boolean
    },
    expectedRevision: number,
  ): Promise<AdminWriteResult>
  resetCreditPolicy(expectedRevision: number): Promise<AdminWriteResult>
  /** 成本/利润概览只读聚合；未接通 / 失败归一为 null，不造假指标。 */
  getOrderMetrics(query?: AdminOrderMetricsQuery): Promise<AdminOrderMetrics | null>
}

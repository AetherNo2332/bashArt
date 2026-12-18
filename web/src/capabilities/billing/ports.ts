/**
 * billing 能力包客户端端口（按能力轴拆分，不打包依赖袋）。
 *
 * - 一条能力轴一个接口；消费方只注入自己需要的端口；
 * - 端口参数 / 返回值只收本包自有类型（`contracts.ts`），不引用 features / app /
 *   其它能力包类型；
 * - 端口只声明形状，不含 IO 实现；真实 HTTP 适配在 `adapter.ts`。
 *
 * 本包只暴露管理员读轴：跨用户账本流水、兑换码批次、单批次兑换码明细；
 * 账本写入 / 兑换 / 人工调账属后端写轴，不在前端能力包内复刻。
 */

import type {
  LedgerPage,
  LedgerQuery,
  RedeemBatchPage,
  RedeemBatchQuery,
  RedeemCodePage,
  RedeemCodeQuery,
} from './contracts'

/** 管理员读轴：分页查看跨用户账本流水、兑换码批次与批次内兑换码（非管理员 403）。 */
export interface BillingAdminReadPort {
  adminLedger(query?: LedgerQuery, signal?: AbortSignal): Promise<LedgerPage>
  redeemBatches(query?: RedeemBatchQuery, signal?: AbortSignal): Promise<RedeemBatchPage>
  redeemCodes(
    batchId: string,
    query?: RedeemCodeQuery,
    signal?: AbortSignal,
  ): Promise<RedeemCodePage>
}

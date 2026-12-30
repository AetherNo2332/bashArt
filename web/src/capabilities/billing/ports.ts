/**
 * billing 能力包客户端端口（按能力轴拆分，不打包依赖袋）。
 *
 * - 一条能力轴一个接口；消费方只注入自己需要的端口；
 * - 端口参数 / 返回值只收本包自有类型（`contracts.ts`），不引用 features / app /
 *   其它能力包类型；
 * - 端口只声明形状，不含 IO 实现；真实 HTTP 适配在 `adapter.ts`。
 *
 * 轴覆盖：管理员读轴（跨用户账本流水 / 批量账户余额 / 兑换码批次与明细 / 订单 / 概览）、
 * 管理员写轴（批次与单码禁用 / 订单核对 / 人工调额）、本人读轴（余额 / 流水）、
 * 本人写轴（自助兑换码核销）。
 */

import type {
  CreateRedeemBatchInput,
  CreditPolicyDTO,
  CreditPolicySnapshot,
  GrantCreditsInput,
  LedgerPage,
  LedgerQuery,
  Order,
  OrderMetrics,
  OrderMetricsQuery,
  OrderPage,
  OrderQuery,
  RedeemBatch,
  RedeemBatchPage,
  RedeemBatchQuery,
  RedeemCode,
  RedeemCodePage,
  RedeemCodeQuery,
  ResolveBatchResult,
  ResolveItem,
  ResolveOrderInput,
  SelfLedgerPage,
  SelfLedgerQuery,
  WalletAccount,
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

/**
 * 管理员账户余额批量读轴：`GET /billing/admin/accounts?user_ids=...`。
 * 一条能力轴一个接口；返回按 user id 键控的真实账户快照（非管理员 403）。
 */
export interface BillingAdminAccountsPort {
  adminAccounts(userIds: string[], signal?: AbortSignal): Promise<Record<string, WalletAccount>>
}

/** 管理员账单订单读轴：订单列表与单码明细。 */
export interface BillingAdminOrderReadPort {
  listOrders(query?: OrderQuery, signal?: AbortSignal): Promise<OrderPage>
  getRedeemCode(codeId: string, signal?: AbortSignal): Promise<RedeemCode>
}

/**
 * 管理员成本/利润概览读轴：`GET /billing/admin/orders/metrics` 只读聚合。
 * 一条能力轴一个接口；未接线 / 失败由调用方按其不可用语义归一，本端口不造零值。
 */
export interface BillingAdminMetricsPort {
  getOrderMetrics(query?: OrderMetricsQuery, signal?: AbortSignal): Promise<OrderMetrics>
}

/**
 * 管理员写轴：批次新建 / 禁用、单码禁用、单订单与批量核对、手工调额。
 * 操作者身份由后端会话解析，前端只透传备注与订单条目，不携带 actor 字段。
 */
export interface BillingAdminWritePort {
  /** 新建兑换码批次；明文码仅在本次响应一次性返回，不落列表回显。 */
  createRedeemBatch(input: CreateRedeemBatchInput, signal?: AbortSignal): Promise<RedeemBatch>
  /** 单订单核对（settle 声明金额 / refund 整单剩余预授权）。 */
  resolveOrder(input: ResolveOrderInput, signal?: AbortSignal): Promise<Order>
  /** 批量核对：逐条成败结果 + 分类计数。 */
  resolveOrdersBatch(items: ResolveItem[], signal?: AbortSignal): Promise<ResolveBatchResult>
  /** 手工调额（赠送 / 扣减）；回执账户携带后端真实 CAS 版本。 */
  grantCredits(input: GrantCreditsInput, signal?: AbortSignal): Promise<WalletAccount>
  disableBatch(batchId: string, note?: string, signal?: AbortSignal): Promise<RedeemBatch>
  disableCode(codeId: string, note?: string, signal?: AbortSignal): Promise<RedeemCode>
}

/** 管理员积分发放策略轴：读取 / CAS 保存 / CAS 重置（非管理员 403；未挂载返回 503）。 */
export interface BillingAdminCreditPolicyPort {
  getCreditPolicy(signal?: AbortSignal): Promise<CreditPolicySnapshot>
  saveCreditPolicy(
    policy: CreditPolicyDTO,
    expectedRevision: number,
    signal?: AbortSignal,
  ): Promise<CreditPolicySnapshot>
  resetCreditPolicy(expectedRevision: number, signal?: AbortSignal): Promise<CreditPolicySnapshot>
}

/** 本人读轴：当前会话账户余额与本人账本流水（非管理员 403）。 */
export interface BillingSelfReadPort {
  account(signal?: AbortSignal): Promise<WalletAccount>
  ledger(query?: SelfLedgerQuery, signal?: AbortSignal): Promise<SelfLedgerPage>
}

/**
 * 本人写轴：自助兑换码核销（`POST /billing/redeem`）。
 * 操作者身份由后端会话解析，前端只透传明文码；回执为核销后的账户快照。
 */
export interface BillingSelfWritePort {
  redeem(code: string, signal?: AbortSignal): Promise<WalletAccount>
}

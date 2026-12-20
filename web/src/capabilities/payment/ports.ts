/**
 * payment 能力包客户端端口（按能力轴拆分，不打包依赖袋）。
 *
 * - 一条能力轴一个接口；消费方只注入自己需要的端口；
 * - 端口参数 / 返回值只收本包自有类型（`contracts.ts`），不引用 features / app /
 *   其它能力包类型；
 * - 端口只声明形状，不含 IO 实现；真实 HTTP 适配在 `adapter.ts`。
 *
 * 两条轴互不混装：
 * - 对账导出轴：按业务日拉取 T+1 对账 CSV 字节；
 * - 管理员读轴：订单 / 对账批次 / 批次明细分页查询（非管理员 403，由后端会话判定）。
 */

import type {
  OrderPage,
  OrderQuery,
  ReconciliationItemPage,
  ReconciliationItemQuery,
  ReconciliationPage,
  ReconciliationQuery,
} from './contracts'

/** 对账导出轴：按日期拉取 T+1 对账 CSV 字节（admin 鉴权由后端会话判定）。 */
export interface PaymentReconciliationPort {
  /**
   * 导出指定日期（`YYYY-MM-DD`）的对账 CSV。
   * @param day 业务日，后端要求非空；空串由后端判 `payment.day`。
   * @param signal 取消信号，原样透传给注入的 fetch 实现。
   * @returns 内容类型为 `text/csv` 的 Blob；失败抛分类化 `PaymentError`，不返回 null。
   */
  exportCsv(day: string, signal?: AbortSignal): Promise<Blob>
}

/**
 * 管理员 CSV 导出轴：订单 / 批次 / 明细三条导出复用既有读筛选，回包是
 * `text/csv` Blob。后端按 `MaxExportRows` 限定导出行数；前端不另造本地上限。
 */
export interface PaymentAdminExportPort {
  /** 导出订单 CSV（复用 OrderQuery 筛选）。 */
  exportOrdersCsv(query?: OrderQuery, signal?: AbortSignal): Promise<Blob>
  /** 导出对账批次 CSV（复用 ReconciliationQuery 筛选）。 */
  exportReconciliationsCsv(query?: ReconciliationQuery, signal?: AbortSignal): Promise<Blob>
  /** 导出对账明细 CSV（runId 必填，复用 ReconciliationItemQuery 筛选）。 */
  exportItemsCsv(runId: string, query?: ReconciliationItemQuery, signal?: AbortSignal): Promise<Blob>
}

/** 管理员读轴：分页查看充值订单、对账批次与批次明细（非管理员 403）。 */
export interface PaymentAdminReadPort {
  listOrders(query?: OrderQuery, signal?: AbortSignal): Promise<OrderPage>
  listReconciliations(
    query?: ReconciliationQuery,
    signal?: AbortSignal,
  ): Promise<ReconciliationPage>
  listReconciliationItems(
    runId: string,
    query?: ReconciliationItemQuery,
    signal?: AbortSignal,
  ): Promise<ReconciliationItemPage>
}

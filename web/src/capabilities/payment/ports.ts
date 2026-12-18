/**
 * payment 能力包客户端端口（按能力轴拆分，不打包依赖袋）。
 *
 * - 一条能力轴一个接口；消费方只注入自己需要的端口；
 * - 端口参数 / 返回值只收本包自有类型（`contracts.ts`），不引用 features / app /
 *   其它能力包类型；
 * - 端口只声明形状，不含 IO 实现；真实 HTTP 适配在 `adapter.ts`。
 *
 * 后端当前可被浏览器消费的只有对账 CSV 导出轴；provider 回调 webhook 与
 * 下单 / 列表链路在本切片没有 web 路由，不纳入客户端端口。
 */

/** 对账导出轴：按日期拉取 T+1 对账 CSV 字节（admin 鉴权由后端会话判定）。 */
export interface PaymentReconciliationPort {
  /**
   * 导出指定日期（`YYYY-MM-DD`）的对账 CSV。
   * @param day 业务日，后端要求非空；空串由后端判 `payment.day`。
   * @param signal 取消信号，原样透传给注入的 fetch 实现。
   * @returns 内容类型为 `text/csv` 的 Blob。
   */
  exportCsv(day: string, signal?: AbortSignal): Promise<Blob>
}

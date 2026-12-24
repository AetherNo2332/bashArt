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
  ChannelCatalogView,
  ChannelConfigView,
  ChannelConfigWrite,
  ChannelProbeResult,
  OrderPage,
  OrderQuery,
  PaymentOrder,
  PaymentSettings,
  PaymentSettingsWrite,
  Product,
  ProductPage,
  ProductQuery,
  ReconcileReport,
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

/**
 * 管理员写轴：手动执行一日对账、向渠道查询一单当前状态、关闭未支付订单。
 * 三条都是后端审计的 admin 写操作（`AdminWrite`）：适配器只转发请求与解码
 * 回执，不在前端重算对账 / 入账 / 状态机规则；失败抛分类化 `PaymentError`。
 */
export interface PaymentAdminWritePort {
  /**
   * 手动执行指定业务日（`YYYY-MM-DD`）对账：`POST /payment/admin/reconciliations`
   * body `{day, provider?}`；`provider` 为空时后端回退到已启用渠道；返回后端真实
   * `ReconcileReport`（day 形如非法由后端判 400）。
   */
  runReconciliation(day: string, provider?: string, signal?: AbortSignal): Promise<ReconcileReport>
  /**
   * 查询一笔订单的渠道最新状态：`POST /payment/admin/orders/{id}/query`，无 body。
   * 回执为后端应用凭据后的 `PaymentOrder`（terminal 订单原样返回）。
   */
  queryOrder(id: string, signal?: AbortSignal): Promise<PaymentOrder>
  /**
   * 关闭一笔未支付订单：`POST /payment/admin/orders/{id}/close`，无 body。
   * 后端先查渠道再决定入账 / 关单；渠道不可用 502 拒绝关闭，返回真实 `PaymentOrder`。
   */
  closeOrder(id: string, signal?: AbortSignal): Promise<PaymentOrder>
}

// ---------------------------------------------------------------------------
// 渠道配置管理面（P1a）：一条能力轴一个窄接口
// ---------------------------------------------------------------------------

/** 管理面读轴：manifest 派生目录 / 脱敏配置列表 / 单渠道脱敏配置。 */
export interface PaymentChannelCatalogPort {
  listChannelCatalog(signal?: AbortSignal): Promise<ChannelCatalogView[]>
  listChannelConfigs(signal?: AbortSignal): Promise<ChannelConfigView[]>
  getChannelConfig(channelId: string, signal?: AbortSignal): Promise<ChannelConfigView>
}

/** 管理面渠道写轴：保存新版本配置 / 启停 / 连通性探测；失败抛分类化 `PaymentError`。 */
export interface PaymentChannelWritePort {
  saveChannelConfig(
    channelId: string,
    write: ChannelConfigWrite,
    signal?: AbortSignal,
  ): Promise<ChannelConfigView>
  enableChannel(
    channelId: string,
    enabled: boolean,
    signal?: AbortSignal,
  ): Promise<ChannelConfigView>
  probeChannel(channelId: string, signal?: AbortSignal): Promise<ChannelProbeResult>
}

/** 管理面单币种 / 汇率设置轴。 */
export interface PaymentSettingsPort {
  getSettings(signal?: AbortSignal): Promise<PaymentSettings>
  updateSettings(
    write: PaymentSettingsWrite,
    signal?: AbortSignal,
  ): Promise<PaymentSettings>
}

/**
 * 管理面商品读轴：分页浏览已存充值商品目录（`GET /payment/admin/products`）。
 * 后端按 `page` / `page_size` 分页，`active` 为精确开关过滤，`keyword` 按 id / 名称子串匹配。
 */
export interface PaymentProductAdminPort {
  listProducts(query?: ProductQuery, signal?: AbortSignal): Promise<ProductPage>
}

/**
 * 管理面商品写轴。读写共用同一 `Product` wire 形状；写回执即后端真实 `Product`，
 * 失败抛分类化 `PaymentError`，不伪造商品或成功回执。
 */
export interface PaymentProductWritePort {
  createProduct(product: Product, signal?: AbortSignal): Promise<Product>
  updateProduct(id: string, product: Product, signal?: AbortSignal): Promise<Product>
  activateProduct(id: string, active: boolean, signal?: AbortSignal): Promise<Product>
}

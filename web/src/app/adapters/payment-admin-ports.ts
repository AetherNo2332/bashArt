import type {
  ChannelCatalogView,
  ChannelConfigField,
  ChannelConfigView,
  ChannelConfigWrite,
  OrderQuery,
  PaymentAdminExportPort,
  PaymentAdminReadPort,
  PaymentAdminWritePort,
  PaymentChannelCatalogPort,
  PaymentChannelWritePort,
  PaymentOrder,
  PaymentProductAdminPort,
  PaymentProductWritePort,
  PaymentSettings,
  PaymentSettingsPort,
  PaymentSettingsWrite,
  Product,
  ProductQuery,
  ReconcileReport,
  ReconciliationItemQuery,
  ReconciliationQuery,
} from '@/capabilities/payment'
import type {
  AdminFailure,
  AdminListPage,
  AdminPaymentOrderQuery,
  AdminPaymentOrderResult,
  AdminPaymentOrderView,
  AdminPaymentProductQuery,
  AdminPaymentReconcileReport,
  AdminPaymentReconcileResult,
  AdminPaymentReconciliationItemQuery,
  AdminPaymentReconciliationQuery,
  AdminPorts,
  AdminRow,
  AdminWriteResult,
  PaymentChannelUnavailable,
} from '@/features/admin'
// 域 DTO 由 AdminPorts 方法签名反推，避免跨门面深层 import（G1）；
// 真源仍是 `features/admin/model/types.ts`，由 `model/ports.ts` 引用并经门面导出。
type AdminPaymentChannelCatalog = NonNullable<
  Awaited<ReturnType<AdminPorts['listPaymentChannelCatalog']>>
>[number]
type AdminPaymentChannelConfig = NonNullable<
  Awaited<ReturnType<AdminPorts['listPaymentChannelConfigs']>>
>[number]
type AdminPaymentChannelField = AdminPaymentChannelCatalog['fields'][number]
type AdminPaymentChannelWrite = Parameters<AdminPorts['savePaymentChannelConfig']>[1]
type AdminPaymentProbeResult = NonNullable<
  Awaited<ReturnType<AdminPorts['probePaymentChannel']>>
>
type AdminPaymentProduct = Parameters<AdminPorts['createPaymentProduct']>[0]
type AdminPaymentSettings = NonNullable<Awaited<ReturnType<AdminPorts['getPaymentSettings']>>>
type AdminPaymentSettingsWrite = Parameters<AdminPorts['updatePaymentSettings']>[0]
type AdminPaymentChannelCapabilities = AdminPaymentChannelCatalog['capabilities']

/**
 * payment 能力包 → admin 域端口翻译（装配层薄转发）。
 *
 * 仅映射后端真实存在且可被浏览器消费的轴：
 * - 读轴：`GET /payment/admin/orders`、`GET /payment/admin/reconciliations`、
 *   `GET /payment/admin/reconciliations/{run_id}/items`、`GET /payment/admin/products`；
 *   域 query 映射为后端真实筛选项（含 `page` / `page_size`），空值不下发，
 *   不伪造后端没有的筛选；
 * - 导出轴：订单 / 已存对账批次 / 对账明细三条 `export.csv`；
 * - 写轴：`POST /payment/admin/reconciliations`（手动对账）、
 *   `POST /payment/admin/orders/{id}/query|close|refund`（查单 / 关单 / 退款）。
 *
 * 适配器只做字段改名 / 展示拼接，不重算支付规则：不算金额、不判权限、不造 URL；
 * 金额不做币种换算，`amount` 仅拼展示串（`amount_cents` + `currency`）。
 *
 * 错误约定：
 * - 读轴：能力包分类化 `PaymentError` 原样上抛（调用方据此落不可用态，不伪造空页）；
 * - 导出轴：分类化失败原样上抛（`AdminFailure` 形状；forbidden / 校验 / 网络 /
 *   unavailable 均保留），不归一为 null、不伪造文件；
 * - 写轴：分类化失败转为可判别回执 `{ok:false, kind, message, status, code}`；
 *   成功回执只携带后端真实返回的对账报告 / 订单视图。
 */
export type PaymentAdminCapability =
  Pick<PaymentAdminReadPort, 'listOrders' | 'listReconciliations' | 'listReconciliationItems'> &
  PaymentAdminExportPort &
  PaymentAdminWritePort &
  // 管理面四轴可选：旧装配 / 窄测 mock 未提供时 fail-closed 到 fallback，不破坏存量调用。
  Partial<
    PaymentChannelCatalogPort &
      PaymentChannelWritePort &
      PaymentSettingsPort &
      PaymentProductAdminPort &
      PaymentProductWritePort
  >

/** 域查询 → 能力包 OrderQuery（只搬运已声明字段，不补后端不存在的筛选）。 */
function toOrderQuery(query: AdminPaymentOrderQuery = {}): OrderQuery {
  const mapped: OrderQuery = {}
  if (query.status !== undefined) mapped.status = query.status
  if (query.keyword !== undefined) mapped.keyword = query.keyword
  if (query.provider !== undefined) mapped.provider = query.provider
  if (query.timeField !== undefined) mapped.time_field = query.timeField
  if (query.from !== undefined) mapped.from = query.from
  if (query.to !== undefined) mapped.to = query.to
  if (query.page !== undefined) mapped.page = query.page
  if (query.pageSize !== undefined) mapped.page_size = query.pageSize
  return mapped
}

/** 域查询 → 能力包 ReconciliationQuery。 */
function toReconciliationQuery(query: AdminPaymentReconciliationQuery = {}): ReconciliationQuery {
  const mapped: ReconciliationQuery = {}
  if (query.status !== undefined) mapped.status = query.status
  if (query.provider !== undefined) mapped.provider = query.provider
  if (query.from !== undefined) mapped.from = query.from
  if (query.to !== undefined) mapped.to = query.to
  if (query.page !== undefined) mapped.page = query.page
  if (query.pageSize !== undefined) mapped.page_size = query.pageSize
  return mapped
}

/** 域查询 → 能力包 ReconciliationItemQuery（runId 走路径，不在 query 内）。 */
function toItemQuery(query: AdminPaymentReconciliationItemQuery = {}): ReconciliationItemQuery {
  const mapped: ReconciliationItemQuery = {}
  if (query.result !== undefined) mapped.result = query.result
  if (query.page !== undefined) mapped.page = query.page
  if (query.pageSize !== undefined) mapped.page_size = query.pageSize
  return mapped
}

/** 域查询 → 能力包 ProductQuery（active 缺省不下发，避免把「不过滤」误发成 false）。 */
function toProductQuery(query: AdminPaymentProductQuery = {}): ProductQuery {
  const mapped: ProductQuery = {}
  if (query.keyword !== undefined) mapped.keyword = query.keyword
  if (query.active !== undefined) mapped.active = query.active
  if (query.page !== undefined) mapped.page = query.page
  if (query.pageSize !== undefined) mapped.page_size = query.pageSize
  return mapped
}

/** 分类化错误对象 → 域失败事实；不解析 message 猜分类。 */
function toFailure(error: unknown): AdminFailure {
  if (typeof error === 'object' && error !== null) {
    const record = error as Record<string, unknown>
    const rawKind = typeof record.kind === 'string' ? record.kind.trim() : ''
    const kind =
      rawKind.length > 0
        ? rawKind
        : error instanceof Error && error.name === 'AbortError'
          ? 'aborted'
          : 'unknown'
    const message =
      typeof record.message === 'string'
        ? record.message
        : error instanceof Error
          ? error.message
          : ''
    const status = typeof record.status === 'number' ? record.status : 0
    const code = typeof record.code === 'string' ? record.code : ''
    return { kind, message, status, code }
  }
  if (typeof error === 'string') return { kind: 'unknown', message: error, status: 0, code: '' }
  return { kind: 'unknown', message: '', status: 0, code: '' }
}

/** 后端 `PaymentOrder` → 域订单视图（字段逐项搬运，不推导状态）。 */
function orderToView(order: PaymentOrder): AdminPaymentOrderView {
  return {
    id: order.id,
    userId: order.user_id,
    productId: order.product_id,
    productName: order.product_name ?? '',
    provider: order.provider,
    providerOrderId: order.provider_order_id,
    tradeNo: order.trade_no,
    amountCents: order.amount_cents,
    paidCents: order.paid_cents,
    currency: order.currency,
    status: order.status,
    creditedMicrocredits: order.credited_microcredits,
    stockReserved: order.stock_reserved,
    idempotencyKey: order.idempotency_key,
    payUrl: order.pay_url,
    createdAt: order.created_at,
    updatedAt: order.updated_at,
    paidAt: order.paid_at,
    creditedAt: order.credited_at,
    refundedAt: order.refunded_at,
    refundedBy: order.refunded_by,
    refundReason: order.refund_reason,
  }
}

/** 后端 `ReconcileReport` → 域对账摘要投影；空明细归一为空数组。 */
function reportToView(report: ReconcileReport): AdminPaymentReconcileReport {
  return {
    day: report.day,
    runId: report.run_id,
    checked: report.checked,
    mismatched: report.mismatched,
    provider: report.provider ?? '',
    items: report.items ?? [],
  }
}

// ── 管理面 wire ↔ 域投影（只做字段改名，不重算规则）────────────────────────

const UNAVAILABLE_WRITE_RESULT: AdminWriteResult = {
  ok: false,
  kind: 'unavailable',
  message: '',
}

function channelFieldToView(field: ChannelConfigField): AdminPaymentChannelField {
  return {
    name: field.name,
    type: field.type,
    secret: field.secret,
    required: field.required,
    ...(field.default !== undefined ? { default: field.default } : {}),
    ...(field.options !== undefined ? { options: [...field.options] } : {}),
    ...(field.value !== undefined ? { value: field.value } : {}),
    configured: field.configured,
  }
}

function capabilitiesToView(cap: ChannelCatalogView['capabilities']): AdminPaymentChannelCapabilities {
  return {
    queryOrder: cap.query_order,
    closeOrder: cap.close_order,
    tradeBill: cap.trade_bill,
  }
}

function catalogToView(entry: ChannelCatalogView): AdminPaymentChannelCatalog {
  const capabilitiesByVersion: Record<string, AdminPaymentChannelCapabilities> = {}
  for (const [version, cap] of Object.entries(entry.capabilities_by_version ?? {})) {
    capabilitiesByVersion[version] = capabilitiesToView(cap)
  }
  return {
    id: entry.id,
    label: entry.label,
    icon: entry.icon,
    checkoutMode: entry.checkout_mode,
    checkoutModeOptions: [...(entry.checkout_mode_options ?? [])],
    capabilities: capabilitiesToView(entry.capabilities),
    capabilitiesByVersion,
    settlementCurrencies: [...(entry.settlement_currencies ?? [])],
    identityFields: [...(entry.identity_fields ?? [])],
    expiryPolicy: {
      defaultMinutes: entry.expiry_policy.default_minutes,
      minMinutes: entry.expiry_policy.min_minutes,
      maxMinutes: entry.expiry_policy.max_minutes,
    },
    fields: (entry.fields ?? []).map(channelFieldToView),
    paymentMethods: { ...(entry.payment_methods ?? {}) },
    methodsField: entry.methods_field,
  }
}

function configToView(view: ChannelConfigView): AdminPaymentChannelConfig {
  return {
    channelId: view.channel_id,
    enabled: view.enabled,
    version: view.version,
    closeAfterMinutes: view.close_after_minutes,
    fields: (view.fields ?? []).map(channelFieldToView),
    status: view.status,
    updatedAt: view.updated_at,
    updatedBy: view.updated_by,
  }
}

function settingsToView(settings: PaymentSettings): AdminPaymentSettings {
  return {
    defaultCurrency: settings.default_currency,
    usdCnyRateMicros: settings.usd_cny_rate_micros,
    updatedAt: settings.updated_at,
    updatedBy: settings.updated_by,
  }
}

function settingsToWire(write: AdminPaymentSettingsWrite): PaymentSettingsWrite {
  return {
    default_currency: write.defaultCurrency,
    usd_cny_rate_micros: write.usdCnyRateMicros,
  }
}

/** 后端 `duration_mode` 缺省空串 = days；仅 'permanent' 显式归一，其余回落 days。 */
function normalizeDurationMode(raw: string | undefined): 'days' | 'permanent' {
  return raw === 'permanent' ? 'permanent' : 'days'
}

function productToView(product: Product): AdminPaymentProduct {
  return {
    id: product.id,
    name: product.name,
    kind: product.kind,
    microcredits: product.microcredits,
    priceCents: product.price_cents,
    currency: product.currency,
    stock: product.stock,
    active: product.active,
    storageBytes: product.storage_bytes,
    storageDays: product.storage_days,
    durationMode: normalizeDurationMode(product.duration_mode),
    perUserLimit: product.per_user_limit,
  }
}

/**
 * 后端 `Product` → 域列表行。
 * 列取 name / kind / price / stock / status（后端无时间字段，故不产生 time 列）；
 * 其余字段随行携带，供面板「编辑」回填草稿，不在前端重算价格。
 */
function productToRow(product: Product): AdminRow {
  return {
    id: product.id,
    name: product.name,
    kind: product.kind,
    price: `${product.price_cents} ${product.currency}`.trim(),
    priceCents: product.price_cents,
    currency: product.currency,
    stock: product.stock,
    microcredits: product.microcredits,
    storageBytes: product.storage_bytes,
    storageDays: product.storage_days,
    durationMode: product.duration_mode ?? '',
    perUserLimit: product.per_user_limit,
    active: product.active,
    status: product.active ? 'active' : 'disabled',
  }
}

function productToWire(product: AdminPaymentProduct): Product {
  return {
    id: product.id,
    name: product.name,
    kind: product.kind,
    microcredits: product.microcredits,
    price_cents: product.priceCents,
    currency: product.currency,
    stock: product.stock,
    active: product.active,
    storage_bytes: product.storageBytes,
    storage_days: product.storageDays,
    duration_mode: product.durationMode,
    per_user_limit: product.perUserLimit,
  }
}

export function createPaymentAdminPorts(
  payment: PaymentAdminCapability,
  fallback: AdminPorts,
): AdminPorts {
  return {
    ...fallback,

    async listPayments(
      query?: AdminPaymentOrderQuery,
    ): Promise<AdminListPage<AdminRow>> {
      const page = await payment.listOrders(toOrderQuery(query))
      const orders = page.orders ?? []
      const rows: AdminRow[] = orders.map((order) => ({
        order: order.id,
        user: order.user_id,
        productName: order.product_name ?? '',
        provider: order.provider,
        amount: `${order.amount_cents} ${order.currency}`.trim(),
        status: order.status,
        time: order.created_at,
        refundedAt: order.refunded_at,
        refundedBy: order.refunded_by,
        refundReason: order.refund_reason,
      }))
      return { rows, total: page.total, page: page.page }
    },

    async listPaymentReconciliations(
      query?: AdminPaymentReconciliationQuery,
    ): Promise<AdminListPage<AdminRow>> {
      const page = await payment.listReconciliations(toReconciliationQuery(query))
      const runs = page.runs ?? []
      const rows: AdminRow[] = runs.map((run) => ({
        id: run.id,
        day: run.day,
        checked: run.checked,
        mismatched: run.mismatched,
        provider: run.provider ?? '',
        status: run.status,
        time: run.created_at,
      }))
      return { rows, total: page.total, page: page.page }
    },

    async listPaymentReconciliationItems(
      runId: string,
      query?: AdminPaymentReconciliationItemQuery,
    ): Promise<AdminListPage<AdminRow>> {
      const page = await payment.listReconciliationItems(runId, toItemQuery(query))
      const items = page.items ?? []
      const rows: AdminRow[] = items.map((item) => ({
        order: item.payment_order_id,
        kind: item.kind,
        reference: item.id,
        time: item.created_at,
        memo: item.detail,
      }))
      return { rows, total: page.total, page: page.page }
    },

    // 导出轴：分类化失败原样上抛（保留 kind / status / code / message），不吞成 null。
    async exportPaymentOrdersCsv(signal?: AbortSignal): Promise<Blob> {
      return payment.exportOrdersCsv({}, signal)
    },

    async exportPaymentRunsCsv(signal?: AbortSignal): Promise<Blob> {
      return payment.exportReconciliationsCsv({}, signal)
    },

    async exportPaymentItemsCsv(runId: string, signal?: AbortSignal): Promise<Blob> {
      return payment.exportItemsCsv(runId, {}, signal)
    },

    async runPaymentReconciliation(
      day: string,
      provider?: string,
      signal?: AbortSignal,
    ): Promise<AdminPaymentReconcileResult> {
      try {
        const report = await payment.runReconciliation(day, provider, signal)
        return { ok: true, report: reportToView(report) }
      } catch (err) {
        return { ok: false, ...toFailure(err) }
      }
    },

    async queryPaymentOrder(
      orderId: string,
      signal?: AbortSignal,
    ): Promise<AdminPaymentOrderResult> {
      try {
        const order = await payment.queryOrder(orderId, signal)
        return { ok: true, order: orderToView(order) }
      } catch (err) {
        return { ok: false, ...toFailure(err) }
      }
    },

    async closePaymentOrder(
      orderId: string,
      signal?: AbortSignal,
    ): Promise<AdminPaymentOrderResult> {
      try {
        const order = await payment.closeOrder(orderId, signal)
        return { ok: true, order: orderToView(order) }
      } catch (err) {
        return { ok: false, ...toFailure(err) }
      }
    },

    async refundPaymentOrder(
      orderId: string,
      reason?: string,
      signal?: AbortSignal,
    ): Promise<AdminPaymentOrderResult> {
      try {
        const trimmedReason = (reason ?? '').trim()
        const order = await payment.refundOrder(
          orderId,
          trimmedReason.length > 0 ? { reason: trimmedReason } : {},
          signal,
        )
        return { ok: true, order: orderToView(order) }
      } catch (err) {
        return { ok: false, ...toFailure(err) }
      }
    },

    // ── 管理面四轴：读轴分类化错误原样上抛；写轴归一为 AdminWriteResult ────────

    async listPaymentChannelCatalog(): Promise<AdminPaymentChannelCatalog[] | PaymentChannelUnavailable> {
      if (payment.listChannelCatalog === undefined) return null
      const entries = await payment.listChannelCatalog()
      return entries.map(catalogToView)
    },

    async listPaymentChannelConfigs(): Promise<AdminPaymentChannelConfig[] | PaymentChannelUnavailable> {
      if (payment.listChannelConfigs === undefined) return null
      const configs = await payment.listChannelConfigs()
      return configs.map(configToView)
    },

    async getPaymentChannelConfig(channelId: string): Promise<AdminPaymentChannelConfig | PaymentChannelUnavailable> {
      if (payment.getChannelConfig === undefined) return null
      return configToView(await payment.getChannelConfig(channelId))
    },

    async savePaymentChannelConfig(
      channelId: string,
      write: AdminPaymentChannelWrite,
    ): Promise<AdminWriteResult> {
      if (payment.saveChannelConfig === undefined) return UNAVAILABLE_WRITE_RESULT
      const wire: ChannelConfigWrite = {
        enabled: write.enabled,
        close_after_minutes: write.closeAfterMinutes,
        values: write.values,
      }
      try {
        const view = await payment.saveChannelConfig(channelId, wire)
        return { ok: true, key: view.channel_id, revision: view.version }
      } catch (err) {
        return { ok: false, ...toFailure(err) }
      }
    },

    async enablePaymentChannel(channelId: string, enabled: boolean): Promise<AdminWriteResult> {
      if (payment.enableChannel === undefined) return UNAVAILABLE_WRITE_RESULT
      try {
        const view = await payment.enableChannel(channelId, enabled)
        return { ok: true, key: view.channel_id, revision: view.version }
      } catch (err) {
        return { ok: false, ...toFailure(err) }
      }
    },

    async probePaymentChannel(channelId: string): Promise<AdminPaymentProbeResult | PaymentChannelUnavailable> {
      if (payment.probeChannel === undefined) return null
      try {
        const result = await payment.probeChannel(channelId)
        return { ok: result.ok, message: result.message }
      } catch {
        // 探测失败以 null 表达不可用，不伪造 ok:true。
        return null
      }
    },

    async getPaymentSettings(): Promise<AdminPaymentSettings | PaymentChannelUnavailable> {
      if (payment.getSettings === undefined) return null
      return settingsToView(await payment.getSettings())
    },

    async updatePaymentSettings(write: AdminPaymentSettingsWrite): Promise<AdminWriteResult> {
      if (payment.updateSettings === undefined) return UNAVAILABLE_WRITE_RESULT
      try {
        await payment.updateSettings(settingsToWire(write))
        return { ok: true, key: 'payment-settings', revision: null }
      } catch (err) {
        return { ok: false, ...toFailure(err) }
      }
    },

    // 商品目录读轴：GET /payment/admin/products 分页；未提供能力轴时返回 null（诚实缺口）。
    async listPaymentProducts(
      query?: AdminPaymentProductQuery,
    ): Promise<AdminListPage<AdminRow> | PaymentChannelUnavailable> {
      if (payment.listProducts === undefined) return null
      const page = await payment.listProducts(toProductQuery(query))
      const products = page.products ?? []
      return { rows: products.map(productToRow), total: page.total, page: page.page }
    },

    async createPaymentProduct(product: AdminPaymentProduct): Promise<AdminWriteResult> {
      if (payment.createProduct === undefined) return UNAVAILABLE_WRITE_RESULT
      try {
        const created = await payment.createProduct(productToWire(product))
        return { ok: true, key: created.id, revision: null }
      } catch (err) {
        return { ok: false, ...toFailure(err) }
      }
    },

    async updatePaymentProduct(
      id: string,
      product: AdminPaymentProduct,
    ): Promise<AdminWriteResult> {
      if (payment.updateProduct === undefined) return UNAVAILABLE_WRITE_RESULT
      try {
        const updated = await payment.updateProduct(id, productToWire(product))
        return { ok: true, key: updated.id, revision: null }
      } catch (err) {
        return { ok: false, ...toFailure(err) }
      }
    },

    async activatePaymentProduct(id: string, active: boolean): Promise<AdminWriteResult> {
      if (payment.activateProduct === undefined) return UNAVAILABLE_WRITE_RESULT
      try {
        const updated = await payment.activateProduct(id, active)
        return { ok: true, key: updated.id, revision: null }
      } catch (err) {
        return { ok: false, ...toFailure(err) }
      }
    },
  }
}

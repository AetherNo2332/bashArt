/**
 * payment 能力包真实 HTTP 适配器。
 *
 * 职责边界：
 * - 调后端 `/payment/admin/*` 端点，做 wire 响应 ↔ 端口类型、错误分类翻译；
 * - 不在包内重写后端业务规则：不判权限、不算金额、不造资源 URL、不做幂等键、
 *   不复制后端对账 / 回调规则；
 * - 管理写轴只按 wire 形状发送（手动对账 body `{day}`；查单 / 关单无 body，路径 id
 *   经 `encodeURIComponent`），对账分类、入账与关单状态机全部由后端裁决；
 * - 会话 Cookie 由 HttpOnly 头维持，所有请求 `credentials: 'include'`；
 * - AbortSignal 原样透传给注入的 fetch 实现，取消语义保留。
 *
 * 适配器只做翻译：后端缺合同 / 端点时在 `contracts.ts` 缺口注释与最终报告列明，
 * 不前端自造不存在的端点或假成功。
 */

import { HttpError, joinUrl, requestJson, type FetchLike } from '@/foundation/http'
import type {
  ChannelCatalogView,
  ChannelConfigView,
  ChannelConfigWrite,
  ChannelProbeResult,
  OrderPage,
  OrderQuery,
  PaymentError,
  PaymentErrorCode,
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
  RefundOrderRequest,
} from './contracts'
import type {
  PaymentAdminExportPort,
  PaymentAdminReadPort,
  PaymentAdminWritePort,
  PaymentChannelCatalogPort,
  PaymentChannelWritePort,
  PaymentProductAdminPort,
  PaymentProductWritePort,
  PaymentSettingsPort,
} from './ports'

/** 适配器装配依赖：baseUrl 由 app 注入（如 `VITE_API_BASE ?? '/api'`），fetch 实现可伪造。 */
export interface PaymentAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

/** 适配器聚合管理员读写 / CSV 导出与管理面配置轴；app 可按需取任一轴注入。 */
export interface PaymentAdapter
  extends PaymentAdminExportPort,
    PaymentAdminReadPort,
    PaymentAdminWritePort,
    PaymentChannelCatalogPort,
    PaymentChannelWritePort,
    PaymentSettingsPort,
    PaymentProductAdminPort,
    PaymentProductWritePort {}

/** 读取失败响应体的 `{code,message}`；非 JSON 时退化为空 code。 */
function readErrorBody(status: number, text: string): { code: string; message: string } {
  if (text.length === 0) return { code: '', message: `HTTP ${status}` }
  try {
    const body = JSON.parse(text) as { code?: unknown; message?: unknown }
    return {
      code: typeof body.code === 'string' ? body.code : '',
      message: typeof body.message === 'string' ? body.message : `HTTP ${status}`,
    }
  } catch {
    return { code: '', message: `HTTP ${status}` }
  }
}

/** wire code + HTTP status → 分类 kind；未知归 unknown，原始 code 保留。 */
function classify(code: string, status: number, message: string): PaymentError {
  let kind: PaymentErrorCode
  switch (code) {
    case 'payment.invalid_request':
    case 'payment.signature_invalid':
    case 'payment.config_invalid':
    case 'payment.unsupported_operation':
    case 'payment.body':
    case 'payment.day':
    case 'payment.query':
      kind = 'invalid'
      break
    case 'payment.unauthenticated':
      kind = 'unauthenticated'
      break
    case 'payment.forbidden':
      kind = 'forbidden'
      break
    case 'payment.not_found':
    case 'payment.channel_not_found':
      kind = 'not_found'
      break
    case 'payment.route':
      kind = 'route'
      break
    case 'payment.illegal_transition':
    case 'payment.version_conflict':
    case 'payment.reconciliation_running':
    case 'payment.reconciliation_fenced':
      kind = 'conflict'
      break
    case 'payment.method':
      kind = 'method'
      break
    case 'payment.limit_exceeded':
      kind = 'too_many_requests'
      break
    case 'payment.unavailable':
    case 'payment.provider_unavailable':
      kind = 'unavailable'
      break
    default:
      switch (status) {
        case 400:
          kind = 'invalid'
          break
        case 401:
          kind = 'unauthenticated'
          break
        case 403:
          kind = 'forbidden'
          break
        case 404:
          kind = 'route'
          break
        case 405:
          kind = 'method'
          break
        case 409:
          kind = 'conflict'
          break
        case 413:
          kind = 'invalid'
          break
        case 429:
          kind = 'too_many_requests'
          break
        case 502:
        case 503:
          kind = 'unavailable'
          break
        default:
          kind = 'unknown'
      }
  }
  return { kind, status, code, message }
}

/** 已分类错误的类型守卫：适配器内 classify 抛出的错误原样保留。 */
function isPaymentError(err: unknown): err is PaymentError {
  return (
    typeof err === 'object' &&
    err !== null &&
    typeof (err as PaymentError).kind === 'string' &&
    typeof (err as PaymentError).status === 'number' &&
    typeof (err as PaymentError).code === 'string'
  )
}

/** 把底层错误归一为分类化 PaymentError；网络失败 / abort 分别保留语义。 */
function normalize(err: unknown): PaymentError {
  if (isPaymentError(err)) return err
  if (err instanceof HttpError) {
    return classify(err.code ?? '', err.status, err.message)
  }
  if (err instanceof Error && err.name === 'AbortError') {
    return { kind: 'aborted', status: 0, code: '', message: err.message }
  }
  const message = err instanceof Error ? err.message : String(err)
  return { kind: 'network', status: 0, code: '', message }
}

/** 把可选查询对象编码为 URLSearchParams；空值 / 未定义 / 空串省略不下发。 */
function buildParams(query: object): URLSearchParams {
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(query)) {
    if (value === undefined || value === null || value === '') continue
    params.set(key, String(value))
  }
  return params
}

function withoutPagination(query: object): Record<string, unknown> {
  const copy: Record<string, unknown> = { ...(query as Record<string, unknown>) }
  delete copy.page
  delete copy.page_size
  return copy
}

function suffix(query: object): string {
  const params = buildParams(query)
  return params.size > 0 ? `?${params.toString()}` : ''
}

export function createPaymentAdapter(deps: PaymentAdapterDeps): PaymentAdapter {
  const fetchImpl = deps.fetchImpl
  const baseUrl = deps.baseUrl ?? ''

  async function readCsv(path: string, signal?: AbortSignal): Promise<Blob> {
    const response = await fetchImpl(joinUrl(baseUrl, path), {
      method: 'GET',
      credentials: 'include',
      signal,
    })
    if (!response.ok) {
      const text = await response.text()
      const { code, message } = readErrorBody(response.status, text)
      throw classify(code, response.status, message)
    }
    const bytes = await response.arrayBuffer()
    return new Blob([bytes], { type: 'text/csv; charset=utf-8' })
  }

  async function listOrders(query: OrderQuery = {}, signal?: AbortSignal): Promise<OrderPage> {
    return requestJson<OrderPage>(
      joinUrl(baseUrl, `/payment/admin/orders${suffix(query)}`),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
  }

  async function listReconciliations(
    query: ReconciliationQuery = {},
    signal?: AbortSignal,
  ): Promise<ReconciliationPage> {
    return requestJson<ReconciliationPage>(
      joinUrl(baseUrl, `/payment/admin/reconciliations${suffix(query)}`),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
  }

  async function listReconciliationItems(
    runId: string,
    query: ReconciliationItemQuery = {},
    signal?: AbortSignal,
  ): Promise<ReconciliationItemPage> {
    return requestJson<ReconciliationItemPage>(
      joinUrl(baseUrl, `/payment/admin/reconciliations/${encodeURIComponent(runId)}/items${suffix(query)}`),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
  }

  async function exportOrdersCsv(query: OrderQuery = {}, signal?: AbortSignal): Promise<Blob> {
    return readCsv(`/payment/admin/orders/export.csv${suffix(withoutPagination(query))}`, signal)
  }

  async function exportReconciliationsCsv(
    query: ReconciliationQuery = {},
    signal?: AbortSignal,
  ): Promise<Blob> {
    return readCsv(`/payment/admin/reconciliations/export.csv${suffix(withoutPagination(query))}`, signal)
  }

  async function exportItemsCsv(
    runId: string,
    query: ReconciliationItemQuery = {},
    signal?: AbortSignal,
  ): Promise<Blob> {
    return readCsv(
      `/payment/admin/reconciliations/${encodeURIComponent(runId)}/items/export.csv${suffix(withoutPagination(query))}`,
      signal,
    )
  }

  /** 发送带 JSON body 的 admin POST；响应体按 wire JSON 解包。 */
  async function postJson<T>(path: string, body: unknown, signal?: AbortSignal): Promise<T> {
    return requestJson<T>(
      joinUrl(baseUrl, path),
      {
        method: 'POST',
        credentials: 'include',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
        signal,
      },
      fetchImpl,
    )
  }

  /** 发送无 body 的 admin POST（查单 / 关单；actor 由后端会话解析，前端不传）。 */
  async function postWithoutBody<T>(path: string, signal?: AbortSignal): Promise<T> {
    return requestJson<T>(
      joinUrl(baseUrl, path),
      { method: 'POST', credentials: 'include', signal },
      fetchImpl,
    )
  }

  async function runReconciliation(
    day: string,
    provider?: string,
    signal?: AbortSignal,
  ): Promise<ReconcileReport> {
    const trimmedProvider = (provider ?? '').trim()
    const body = trimmedProvider !== '' ? { day, provider: trimmedProvider } : { day }
    return postJson<ReconcileReport>('/payment/admin/reconciliations', body, signal)
  }

  async function queryOrder(id: string, signal?: AbortSignal): Promise<PaymentOrder> {
    return postWithoutBody<PaymentOrder>(
      `/payment/admin/orders/${encodeURIComponent(id)}/query`,
      signal,
    )
  }

  async function closeOrder(id: string, signal?: AbortSignal): Promise<PaymentOrder> {
    return postWithoutBody<PaymentOrder>(
      `/payment/admin/orders/${encodeURIComponent(id)}/close`,
      signal,
    )
  }

  async function refundOrder(
    id: string,
    req: RefundOrderRequest,
    signal?: AbortSignal,
  ): Promise<PaymentOrder> {
    return postJson<PaymentOrder>(
      `/payment/admin/orders/${encodeURIComponent(id)}/refund`,
      req,
      signal,
    )
  }

  /** 发送带 JSON body 的 admin PUT；响应体按 wire JSON 解包。 */
  async function putJson<T>(path: string, body: unknown, signal?: AbortSignal): Promise<T> {
    return requestJson<T>(
      joinUrl(baseUrl, path),
      {
        method: 'PUT',
        credentials: 'include',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
        signal,
      },
      fetchImpl,
    )
  }

  // ── 管理面读轴：目录 / 脱敏配置 / 单渠道配置 ─────────────────────────────

  async function listChannelCatalog(signal?: AbortSignal): Promise<ChannelCatalogView[]> {
    return requestJson<ChannelCatalogView[]>(
      joinUrl(baseUrl, '/payment/admin/channels/catalog'),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
  }

  async function listChannelConfigs(signal?: AbortSignal): Promise<ChannelConfigView[]> {
    return requestJson<ChannelConfigView[]>(
      joinUrl(baseUrl, '/payment/admin/channels'),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
  }

  async function getChannelConfig(
    channelId: string,
    signal?: AbortSignal,
  ): Promise<ChannelConfigView> {
    return requestJson<ChannelConfigView>(
      joinUrl(baseUrl, `/payment/admin/channels/${encodeURIComponent(channelId)}`),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
  }

  // ── 管理面写轴：配置版本 / 启停 / 探测 ───────────────────────────────────

  async function saveChannelConfig(
    channelId: string,
    write: ChannelConfigWrite,
    signal?: AbortSignal,
  ): Promise<ChannelConfigView> {
    // channel_id 只走路径段（后端 handler 以路径回填，body 不携带）；写体仅按 wire 形状下发。
    return putJson<ChannelConfigView>(
      `/payment/admin/channels/${encodeURIComponent(channelId)}/config`,
      write,
      signal,
    )
  }

  async function enableChannel(
    channelId: string,
    enabled: boolean,
    signal?: AbortSignal,
  ): Promise<ChannelConfigView> {
    return postJson<ChannelConfigView>(
      `/payment/admin/channels/${encodeURIComponent(channelId)}/enable`,
      { enabled },
      signal,
    )
  }

  async function probeChannel(
    channelId: string,
    signal?: AbortSignal,
  ): Promise<ChannelProbeResult> {
    return postWithoutBody<ChannelProbeResult>(
      `/payment/admin/channels/${encodeURIComponent(channelId)}/probe`,
      signal,
    )
  }

  // ── 管理面单币种 / 汇率设置 ──────────────────────────────────────────────

  async function getSettings(signal?: AbortSignal): Promise<PaymentSettings> {
    return requestJson<PaymentSettings>(
      joinUrl(baseUrl, '/payment/admin/settings'),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
  }

  async function updateSettings(
    write: PaymentSettingsWrite,
    signal?: AbortSignal,
  ): Promise<PaymentSettings> {
    return putJson<PaymentSettings>('/payment/admin/settings', write, signal)
  }

  // ── 管理面商品读轴：分页目录（GET /payment/admin/products）────────────────

  async function listProducts(
    query: ProductQuery = {},
    signal?: AbortSignal,
  ): Promise<ProductPage> {
    return requestJson<ProductPage>(
      joinUrl(baseUrl, `/payment/admin/products${suffix(query)}`),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
  }

  // ── 管理面商品写轴 ───────────────────────────────────────────────────────

  async function createProduct(product: Product, signal?: AbortSignal): Promise<Product> {
    return postJson<Product>('/payment/admin/products', product, signal)
  }

  async function updateProduct(
    id: string,
    product: Product,
    signal?: AbortSignal,
  ): Promise<Product> {
    return putJson<Product>(`/payment/admin/products/${encodeURIComponent(id)}`, product, signal)
  }

  async function activateProduct(
    id: string,
    active: boolean,
    signal?: AbortSignal,
  ): Promise<Product> {
    return postJson<Product>(
      `/payment/admin/products/${encodeURIComponent(id)}/active`,
      { active },
      signal,
    )
  }

  const run = <T>(fn: () => Promise<T>): Promise<T> =>
    fn().catch((err) => {
      throw normalize(err)
    })

  return {
    exportOrdersCsv: (query, signal) => run(() => exportOrdersCsv(query, signal)),
    exportReconciliationsCsv: (query, signal) => run(() => exportReconciliationsCsv(query, signal)),
    exportItemsCsv: (runId, query, signal) => run(() => exportItemsCsv(runId, query, signal)),
    listOrders: (query, signal) => run(() => listOrders(query, signal)),
    listReconciliations: (query, signal) => run(() => listReconciliations(query, signal)),
    listReconciliationItems: (runId, query, signal) =>
      run(() => listReconciliationItems(runId, query, signal)),
    runReconciliation: (day, provider, signal) => run(() => runReconciliation(day, provider, signal)),
    queryOrder: (id, signal) => run(() => queryOrder(id, signal)),
    closeOrder: (id, signal) => run(() => closeOrder(id, signal)),
    refundOrder: (id, req, signal) => run(() => refundOrder(id, req, signal)),
    listChannelCatalog: (signal) => run(() => listChannelCatalog(signal)),
    listChannelConfigs: (signal) => run(() => listChannelConfigs(signal)),
    getChannelConfig: (channelId, signal) => run(() => getChannelConfig(channelId, signal)),
    saveChannelConfig: (channelId, write, signal) =>
      run(() => saveChannelConfig(channelId, write, signal)),
    enableChannel: (channelId, enabled, signal) =>
      run(() => enableChannel(channelId, enabled, signal)),
    probeChannel: (channelId, signal) => run(() => probeChannel(channelId, signal)),
    getSettings: (signal) => run(() => getSettings(signal)),
    updateSettings: (write, signal) => run(() => updateSettings(write, signal)),
    listProducts: (query, signal) => run(() => listProducts(query, signal)),
    createProduct: (product, signal) => run(() => createProduct(product, signal)),
    updateProduct: (id, product, signal) => run(() => updateProduct(id, product, signal)),
    activateProduct: (id, active, signal) => run(() => activateProduct(id, active, signal)),
  }
}

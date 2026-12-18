/**
 * billing 能力包真实 HTTP 适配器。
 *
 * 职责边界：
 * - 调后端 `/billing/admin/*` 端点，做 wire 响应 ↔ 端口类型、错误分类翻译；
 * - 不在包内重写后端业务规则：不算金额、不判权限、不生成兑换码、不造资源 URL；
 * - 会话 Cookie 由 HttpOnly 头维持，所有请求 `credentials: 'include'`；
 * - AbortSignal 原样透传给注入的 fetch 实现，取消语义保留。
 */

import { HttpError, requestJson, type FetchLike } from '@/foundation/http'
import type {
  BillingError,
  BillingErrorCode,
  LedgerPage,
  LedgerQuery,
  RedeemBatchPage,
  RedeemBatchQuery,
  RedeemCodePage,
  RedeemCodeQuery,
} from './contracts'
import type { BillingAdminReadPort } from './ports'

/** 适配器装配依赖：baseUrl 由 app 注入（如 `VITE_API_BASE ?? '/api'`），fetch 实现可伪造。 */
export interface BillingAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

/** 适配器即管理员读轴端口；app 可直接注入。 */
export type BillingAdapter = BillingAdminReadPort

function joinUrl(baseUrl: string, path: string): string {
  const base = baseUrl.replace(/\/$/, '')
  return `${base}${path}`
}

/** wire code + HTTP status → 分类 kind；未知归 unknown，原始 code 保留。 */
function classify(code: string, status: number, message: string): BillingError {
  let kind: BillingErrorCode
  switch (code) {
    case 'billing.invalid_request':
    case 'billing.body':
    case 'billing.action':
      kind = 'invalid'
      break
    case 'billing.unauthenticated':
      kind = 'unauthenticated'
      break
    case 'billing.forbidden':
      kind = 'forbidden'
      break
    case 'billing.not_found':
      kind = 'not_found'
      break
    case 'billing.route':
      kind = 'route'
      break
    case 'billing.illegal_transition':
    case 'billing.refund_exceeds':
      kind = 'conflict'
      break
    case 'billing.method':
      kind = 'method'
      break
    case 'billing.limit_exceeded':
      kind = 'too_many_requests'
      break
    case 'billing.insufficient_credits':
      kind = 'payment_required'
      break
    case 'billing.unavailable':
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
        case 402:
          kind = 'payment_required'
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
        case 429:
          kind = 'too_many_requests'
          break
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
function isBillingError(err: unknown): err is BillingError {
  return (
    typeof err === 'object' &&
    err !== null &&
    typeof (err as BillingError).kind === 'string' &&
    typeof (err as BillingError).status === 'number' &&
    typeof (err as BillingError).code === 'string'
  )
}

/** 把底层错误归一为分类化 BillingError；网络失败 / abort 分别保留语义。 */
function normalize(err: unknown): BillingError {
  if (isBillingError(err)) return err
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

function suffix(query: object): string {
  const params = buildParams(query)
  return params.size > 0 ? `?${params.toString()}` : ''
}

export function createBillingAdapter(deps: BillingAdapterDeps): BillingAdapter {
  const fetchImpl = deps.fetchImpl
  const baseUrl = deps.baseUrl ?? ''

  async function adminLedger(query: LedgerQuery = {}, signal?: AbortSignal): Promise<LedgerPage> {
    return requestJson<LedgerPage>(
      joinUrl(baseUrl, `/billing/admin/ledger${suffix(query)}`),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
  }

  async function redeemBatches(
    query: RedeemBatchQuery = {},
    signal?: AbortSignal,
  ): Promise<RedeemBatchPage> {
    return requestJson<RedeemBatchPage>(
      joinUrl(baseUrl, `/billing/admin/redeem-batches${suffix(query)}`),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
  }

  async function redeemCodes(
    batchId: string,
    query: RedeemCodeQuery = {},
    signal?: AbortSignal,
  ): Promise<RedeemCodePage> {
    return requestJson<RedeemCodePage>(
      joinUrl(baseUrl, `/billing/admin/redeem-batches/${encodeURIComponent(batchId)}/codes${suffix(query)}`),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
  }

  const run = <T>(fn: () => Promise<T>): Promise<T> =>
    fn().catch((err) => {
      throw normalize(err)
    })

  return {
    adminLedger: (query, signal) => run(() => adminLedger(query, signal)),
    redeemBatches: (query, signal) => run(() => redeemBatches(query, signal)),
    redeemCodes: (batchId, query, signal) => run(() => redeemCodes(batchId, query, signal)),
  }
}

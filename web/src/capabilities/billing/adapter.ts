/**
 * billing 能力包真实 HTTP 适配器。
 *
 * 职责边界：
 * - 调后端 `/billing/admin/*` 端点，做 wire 响应 ↔ 端口类型、错误分类翻译；
 * - 不在包内重写后端业务规则：不算金额、不判权限、不生成兑换码、不造资源 URL；
 * - 会话 Cookie 由 HttpOnly 头维持，所有请求 `credentials: 'include'`；
 * - AbortSignal 原样透传给注入的 fetch 实现，取消语义保留。
 */

import { HttpError, joinUrl, requestJson, type FetchLike } from '@/foundation/http'
import type {
  AdminAccountsWire,
  BillingError,
  BillingErrorCode,
  CreateRedeemBatchInput,
  CreditPolicyDTO,
  CreditPolicySnapshot,
  CreditPolicyWire,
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
import type {
  BillingAdminAccountsPort,
  BillingAdminMetricsPort,
  BillingAdminOrderReadPort,
  BillingAdminReadPort,
  BillingAdminCreditPolicyPort,
  BillingAdminWritePort,
  BillingSelfReadPort,
  BillingSelfWritePort,
} from './ports'

/** 适配器装配依赖：baseUrl 由 app 注入（如 `VITE_API_BASE ?? '/api'`），fetch 实现可伪造。 */
export interface BillingAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

/** 适配器聚合管理员读轴、账户余额读轴、订单读轴、成本/利润概览读轴、写轴与本人读写轴；app 可按需取任一轴注入。 */
export interface BillingAdapter
  extends BillingAdminReadPort,
    BillingAdminAccountsPort,
    BillingAdminOrderReadPort,
    BillingAdminMetricsPort,
    BillingAdminCreditPolicyPort,
    BillingAdminWritePort,
    BillingSelfReadPort,
    BillingSelfWritePort {}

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
    case 'billing.redeem_code_expired':
      kind = 'code_expired'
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

function creditPolicyFromWire(wire: CreditPolicyWire): CreditPolicyDTO {
  return {
    signupBonusMicrocredits: wire.signup_bonus_microcredits,
    checkinBonusMicrocredits: wire.checkin_bonus_microcredits,
    enabled: wire.enabled === true,
    dailyCheckinEnabled: wire.daily_checkin_enabled === true,
  }
}

function creditPolicyToWire(policy: CreditPolicyDTO): CreditPolicyWire {
  return {
    signup_bonus_microcredits: policy.signupBonusMicrocredits,
    checkin_bonus_microcredits: policy.checkinBonusMicrocredits,
    enabled: policy.enabled,
    daily_checkin_enabled: policy.dailyCheckinEnabled,
  }
}

function creditPolicySnapshotFromEnvelope(envelope: {
  policy?: CreditPolicyWire | null
  revision?: number
}): CreditPolicySnapshot {
  if (!envelope.policy || typeof envelope.revision !== 'number' || !Number.isFinite(envelope.revision)) {
    throw normalize(new Error('billing credit policy envelope missing'))
  }
  return {
    policy: creditPolicyFromWire(envelope.policy),
    revision: envelope.revision,
  }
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

  async function adminAccounts(
    userIds: string[],
    signal?: AbortSignal,
  ): Promise<Record<string, WalletAccount>> {
    // 空集合不发请求：后端把空 user_ids 判为 400，本地直接返回空真源。
    if (userIds.length === 0) return {}
    const ids = userIds.map((id) => encodeURIComponent(id)).join(',')
    const envelope = await requestJson<AdminAccountsWire>(
      joinUrl(baseUrl, `/billing/admin/accounts?user_ids=${ids}`),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
    if (!envelope.accounts || typeof envelope.accounts !== 'object') {
      throw normalize(new Error('billing accounts envelope missing'))
    }
    return envelope.accounts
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

  async function listOrders(query: OrderQuery = {}, signal?: AbortSignal): Promise<OrderPage> {
    return requestJson<OrderPage>(
      joinUrl(baseUrl, `/billing/admin/orders${suffix(query)}`),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
  }

  async function getOrderMetrics(
    query: OrderMetricsQuery = {},
    signal?: AbortSignal,
  ): Promise<OrderMetrics> {
    return requestJson<OrderMetrics>(
      joinUrl(baseUrl, `/billing/admin/orders/metrics${suffix(query)}`),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
  }

  async function getRedeemCode(codeId: string, signal?: AbortSignal): Promise<RedeemCode> {
    const envelope = await requestJson<{ code?: RedeemCode }>(
      joinUrl(baseUrl, `/billing/admin/redeem-codes/${encodeURIComponent(codeId)}`),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
    if (!envelope.code) throw normalize(new Error('billing redeem code envelope missing'))
    return envelope.code
  }

  async function account(signal?: AbortSignal): Promise<WalletAccount> {
    const envelope = await requestJson<{ account?: WalletAccount }>(
      joinUrl(baseUrl, '/billing/account'),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
    if (!envelope.account) throw normalize(new Error('billing account envelope missing'))
    return envelope.account
  }

  async function ledger(query: SelfLedgerQuery = {}, signal?: AbortSignal): Promise<SelfLedgerPage> {
    return requestJson<SelfLedgerPage>(
      joinUrl(baseUrl, `/billing/ledger${suffix(query)}`),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
  }

  async function redeem(code: string, signal?: AbortSignal): Promise<WalletAccount> {
    const envelope = await requestJson<{ account?: WalletAccount }>(
      joinUrl(baseUrl, '/billing/redeem'),
      {
        method: 'POST',
        credentials: 'include',
        signal,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ code }),
      },
      fetchImpl,
    )
    if (!envelope.account) throw normalize(new Error('billing account envelope missing'))
    return envelope.account
  }

  async function disableBatch(
    batchId: string,
    note?: string,
    signal?: AbortSignal,
  ): Promise<RedeemBatch> {
    const envelope = await requestJson<{ batch?: RedeemBatch }>(
      joinUrl(baseUrl, `/billing/admin/redeem-batches/${encodeURIComponent(batchId)}/disable`),
      {
        method: 'POST',
        credentials: 'include',
        signal,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ note: note ?? '' }),
      },
      fetchImpl,
    )
    if (!envelope.batch) throw normalize(new Error('billing batch envelope missing'))
    return envelope.batch
  }

  async function disableCode(
    codeId: string,
    note?: string,
    signal?: AbortSignal,
  ): Promise<RedeemCode> {
    const envelope = await requestJson<{ code?: RedeemCode }>(
      joinUrl(baseUrl, `/billing/admin/redeem-codes/${encodeURIComponent(codeId)}/disable`),
      {
        method: 'POST',
        credentials: 'include',
        signal,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ note: note ?? '' }),
      },
      fetchImpl,
    )
    if (!envelope.code) throw normalize(new Error('billing code envelope missing'))
    return envelope.code
  }

  async function createRedeemBatch(
    input: CreateRedeemBatchInput,
    signal?: AbortSignal,
  ): Promise<RedeemBatch> {
    const envelope = await requestJson<{ batch?: RedeemBatch }>(
      joinUrl(baseUrl, '/billing/admin/redeem-batches'),
      {
        method: 'POST',
        credentials: 'include',
        signal,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          microcredits: input.microcredits,
          count: input.count,
          note: input.note ?? '',
          ...(input.expiresAt ? { expires_at: input.expiresAt } : {}),
        }),
      },
      fetchImpl,
    )
    if (!envelope.batch) throw normalize(new Error('billing batch envelope missing'))
    return envelope.batch
  }

  async function resolveOrder(input: ResolveOrderInput, signal?: AbortSignal): Promise<Order> {
    return requestJson<Order>(
      joinUrl(baseUrl, '/billing/orders'),
      {
        method: 'POST',
        credentials: 'include',
        signal,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          action: 'resolve',
          order_id: input.orderId,
          admin_action: input.action,
          microcredits: input.amountMicrocredits,
          note: input.note ?? '',
        }),
      },
      fetchImpl,
    )
  }

  async function resolveOrdersBatch(
    items: ResolveItem[],
    signal?: AbortSignal,
  ): Promise<ResolveBatchResult> {
    return requestJson<ResolveBatchResult>(
      joinUrl(baseUrl, '/billing/admin/orders/resolve-batch'),
      {
        method: 'POST',
        credentials: 'include',
        signal,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ items }),
      },
      fetchImpl,
    )
  }

  async function grantCredits(
    input: GrantCreditsInput,
    signal?: AbortSignal,
  ): Promise<WalletAccount> {
    const envelope = await requestJson<{ account?: WalletAccount }>(
      joinUrl(baseUrl, '/billing/admin/grant'),
      {
        method: 'POST',
        credentials: 'include',
        signal,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          user_id: input.userId,
          microcredits: input.amountMicrocredits,
          memo: input.memo ?? '',
        }),
      },
      fetchImpl,
    )
    if (!envelope.account) throw normalize(new Error('billing account envelope missing'))
    return envelope.account
  }

  async function getCreditPolicy(signal?: AbortSignal): Promise<CreditPolicySnapshot> {
    const envelope = await requestJson<{ policy?: CreditPolicyWire | null; revision?: number }>(
      joinUrl(baseUrl, '/billing/admin/credit-policy'),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
    return creditPolicySnapshotFromEnvelope(envelope)
  }

  async function saveCreditPolicy(
    policy: CreditPolicyDTO,
    expectedRevision: number,
    signal?: AbortSignal,
  ): Promise<CreditPolicySnapshot> {
    const envelope = await requestJson<{ policy?: CreditPolicyWire | null; revision?: number }>(
      joinUrl(baseUrl, '/billing/admin/credit-policy'),
      {
        method: 'PUT',
        credentials: 'include',
        signal,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          policy: creditPolicyToWire(policy),
          expected_revision: expectedRevision,
        }),
      },
      fetchImpl,
    )
    return creditPolicySnapshotFromEnvelope(envelope)
  }

  async function resetCreditPolicy(
    expectedRevision: number,
    signal?: AbortSignal,
  ): Promise<CreditPolicySnapshot> {
    const envelope = await requestJson<{ policy?: CreditPolicyWire | null; revision?: number }>(
      joinUrl(baseUrl, '/billing/admin/credit-policy/reset'),
      {
        method: 'POST',
        credentials: 'include',
        signal,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ expected_revision: expectedRevision }),
      },
      fetchImpl,
    )
    return creditPolicySnapshotFromEnvelope(envelope)
  }

  const run = <T>(fn: () => Promise<T>): Promise<T> =>
    fn().catch((err) => {
      throw normalize(err)
    })

  return {
    adminLedger: (query, signal) => run(() => adminLedger(query, signal)),
    adminAccounts: (userIds, signal) => run(() => adminAccounts(userIds, signal)),
    redeemBatches: (query, signal) => run(() => redeemBatches(query, signal)),
    redeemCodes: (batchId, query, signal) => run(() => redeemCodes(batchId, query, signal)),
    listOrders: (query, signal) => run(() => listOrders(query, signal)),
    getOrderMetrics: (query, signal) => run(() => getOrderMetrics(query, signal)),
    getRedeemCode: (codeId, signal) => run(() => getRedeemCode(codeId, signal)),
    createRedeemBatch: (input, signal) => run(() => createRedeemBatch(input, signal)),
    resolveOrder: (input, signal) => run(() => resolveOrder(input, signal)),
    resolveOrdersBatch: (items, signal) => run(() => resolveOrdersBatch(items, signal)),
    grantCredits: (input, signal) => run(() => grantCredits(input, signal)),
    disableBatch: (batchId, note, signal) => run(() => disableBatch(batchId, note, signal)),
    disableCode: (codeId, note, signal) => run(() => disableCode(codeId, note, signal)),
    getCreditPolicy: (signal) => run(() => getCreditPolicy(signal)),
    saveCreditPolicy: (policy, expectedRevision, signal) =>
      run(() => saveCreditPolicy(policy, expectedRevision, signal)),
    resetCreditPolicy: (expectedRevision, signal) =>
      run(() => resetCreditPolicy(expectedRevision, signal)),
    account: (signal) => run(() => account(signal)),
    ledger: (query, signal) => run(() => ledger(query, signal)),
    redeem: (code, signal) => run(() => redeem(code, signal)),
  }
}

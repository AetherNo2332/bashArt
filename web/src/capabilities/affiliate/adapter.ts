/**
 * affiliate 能力包真实 HTTP 适配器。
 *
 * 职责边界：
 * - 调后端 `/affiliate/*` 端点，做 wire DTO ↔ 端口类型、错误分类翻译；
 * - 不在包内重写后端业务规则：不算佣金、不判归属、不写 policysettings；
 * - 会话 Cookie 由 HttpOnly 头维持，所有请求 `credentials: 'include'`；
 * - AbortSignal 原样透传给注入的 fetch 实现，取消语义保留。
 */

import { HttpError, joinUrl, requestJson, type FetchLike } from '@/foundation/http'
import type {
  AffiliateAdminPromoterWire,
  AffiliateBindRequest,
  AffiliateBindResult,
  AffiliateBonusPolicySaveRequest,
  AffiliateBonusPolicySnapshotWire,
  AffiliateBonusStatus,
  AffiliateCheckinGrant,
  AffiliateCommissionPage,
  AffiliateCommissionQuery,
  AffiliateEligibilityView,
  AffiliateError,
  AffiliateErrorCode,
  AffiliateReferralInviteePage,
  AffiliateReferralInviteeQuery,
  AffiliateReferralOverview,
  AffiliateSettings,
} from './contracts'
import type {
  AffiliateAdminPolicyPort,
  AffiliateAdminPort,
  AffiliateAdminPromoterPort,
  AffiliateBindPort,
  AffiliateBonusPort,
  AffiliateEligibilityPort,
  AffiliateOverviewReaderPort,
  AffiliateSettingsPort,
} from './ports'

/** 适配器装配依赖：baseUrl 由 app 注入（如 `VITE_API_BASE ?? '/api'`），fetch 实现可伪造。 */
export interface AffiliateAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

/** 适配器聚合绑定 / 策略 / 后台佣金 / 后台推广者 / 用户推广读 / 奖励签到 / 资格判定轴；app 可按需取任一轴注入。 */
export interface AffiliateAdapter
  extends AffiliateBindPort,
    AffiliateSettingsPort,
    AffiliateAdminPort,
    AffiliateAdminPromoterPort,
    AffiliateAdminPolicyPort,
    AffiliateOverviewReaderPort,
    AffiliateBonusPort,
    AffiliateEligibilityPort {}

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
function classify(code: string, status: number, message: string): AffiliateError {
  let kind: AffiliateErrorCode
  switch (code) {
    case 'affiliate.invalid':
      kind = 'invalid'
      break
    case 'affiliate.unauthenticated':
      kind = 'unauthenticated'
      break
    case 'affiliate.forbidden':
      kind = 'forbidden'
      break
    case 'affiliate.not_found':
      kind = 'not_found'
      break
    case 'affiliate.unavailable':
      kind = 'unavailable'
      break
    case 'affiliate.route':
      kind = 'route'
      break
    case 'affiliate.method':
      kind = 'method'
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
        case 503:
          kind = 'unavailable'
          break
        default:
          kind = 'unknown'
      }
  }
  return { kind, status, code, message }
}

function isAffiliateError(err: unknown): err is AffiliateError {
  return (
    typeof err === 'object' &&
    err !== null &&
    typeof (err as AffiliateError).kind === 'string' &&
    typeof (err as AffiliateError).status === 'number' &&
    typeof (err as AffiliateError).code === 'string'
  )
}

function normalize(err: unknown): AffiliateError {
  if (isAffiliateError(err)) return err
  if (err instanceof HttpError) {
    return classify(err.code ?? '', err.status, err.message)
  }
  if (err instanceof Error && err.name === 'AbortError') {
    return { kind: 'aborted', status: 0, code: '', message: err.message }
  }
  const message = err instanceof Error ? err.message : String(err)
  return { kind: 'network', status: 0, code: '', message }
}

export function createAffiliateAdapter(deps: AffiliateAdapterDeps): AffiliateAdapter {
  const fetchImpl = deps.fetchImpl
  const baseUrl = deps.baseUrl ?? ''

  async function getJson<T>(path: string, signal?: AbortSignal): Promise<T> {
    return requestJson<T>(
      joinUrl(baseUrl, path),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
  }

  async function postJson<T>(path: string, body: unknown, signal?: AbortSignal): Promise<T> {
    return requestJson<T>(
      joinUrl(baseUrl, path),
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'include',
        body: JSON.stringify(body),
        signal,
      },
      fetchImpl,
    )
  }

  async function putJson<T>(path: string, body: unknown, signal?: AbortSignal): Promise<T> {
    return requestJson<T>(
      joinUrl(baseUrl, path),
      {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'include',
        body: JSON.stringify(body),
        signal,
      },
      fetchImpl,
    )
  }

  function paged(query: { page?: number; page_size?: number }): string {
    const params = new URLSearchParams()
    if (query.page !== undefined) params.set('page', String(query.page))
    if (query.page_size !== undefined) params.set('page_size', String(query.page_size))
    return params.size > 0 ? `?${params.toString()}` : ''
  }

  const adapter: AffiliateAdapter = {
    bind: (req: AffiliateBindRequest, signal) =>
      postJson<AffiliateBindResult>('/affiliate/bind', req, signal),
    settings: (signal) => getJson<AffiliateSettings>('/affiliate/settings', signal),
    commissions: (query: AffiliateCommissionQuery = {}, signal) =>
      getJson<AffiliateCommissionPage>(`/affiliate/admin/commissions${paged(query)}`, signal),
    adminPromoter: (userId, signal) =>
      getJson<AffiliateAdminPromoterWire>(
        `/affiliate/admin/promoters/${encodeURIComponent(userId)}`,
        signal,
      ),
    getBonusPolicy: (signal) => getJson<AffiliateBonusPolicySnapshotWire>('/affiliate/admin/policy', signal),
    saveBonusPolicy: (req, signal) =>
      putJson<AffiliateBonusPolicySnapshotWire>('/affiliate/admin/policy', req, signal),
    resetBonusPolicy: (expectedRevision, signal) =>
      postJson<AffiliateBonusPolicySnapshotWire>('/affiliate/admin/policy/reset', { expected_revision: expectedRevision }, signal),
    overview: (signal) => getJson<AffiliateReferralOverview>('/affiliate/overview', signal),
    invitees: (query: AffiliateReferralInviteeQuery = {}, signal) =>
      getJson<AffiliateReferralInviteePage>(`/affiliate/invitees${paged(query)}`, signal),
    ownCommissions: (query: AffiliateCommissionQuery = {}, signal) =>
      getJson<AffiliateCommissionPage>(`/affiliate/commissions${paged(query)}`, signal),
    bonusStatus: (signal) => getJson<AffiliateBonusStatus>('/affiliate/bonus', signal),
    checkin: (signal) => postJson<AffiliateCheckinGrant>('/affiliate/checkin', {}, signal),
    eligibility: (signal) => getJson<AffiliateEligibilityView>('/affiliate/eligibility', signal),
  }

  const run = <T>(fn: () => Promise<T>): Promise<T> =>
    fn().catch((err) => {
      throw normalize(err)
    })

  return {
    bind: (req, signal) => run(() => adapter.bind(req, signal)),
    settings: (signal) => run(() => adapter.settings(signal)),
    commissions: (query, signal) => run(() => adapter.commissions(query, signal)),
    adminPromoter: (userId, signal) => run(() => adapter.adminPromoter(userId, signal)),
    getBonusPolicy: (signal) => run(() => adapter.getBonusPolicy(signal)),
    saveBonusPolicy: (req, signal) => run(() => adapter.saveBonusPolicy(req, signal)),
    resetBonusPolicy: (expectedRevision, signal) => run(() => adapter.resetBonusPolicy(expectedRevision, signal)),
    overview: (signal) => run(() => adapter.overview(signal)),
    invitees: (query, signal) => run(() => adapter.invitees(query, signal)),
    ownCommissions: (query, signal) => run(() => adapter.ownCommissions(query, signal)),
    bonusStatus: (signal) => run(() => adapter.bonusStatus(signal)),
    checkin: (signal) => run(() => adapter.checkin(signal)),
    eligibility: (signal) => run(() => adapter.eligibility(signal)),
  }
}

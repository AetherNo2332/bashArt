import { HttpError, requestJson, type FetchLike } from '@/foundation/http'
import type {
  BillingAccount,
  BillingError,
  BillingErrorCode,
  BillingLedgerResponse,
  BillingOrder,
  BillingRedeemBatch,
} from './contracts'
import type { BillingAdminPort, BillingWalletPort } from './ports'

export interface BillingAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

export interface BillingAdapter extends BillingWalletPort, BillingAdminPort {}

function joinUrl(baseUrl: string, path: string): string {
  return `${baseUrl.replace(/\/$/, '')}${path}`
}

function classify(code: string, status: number, message: string): BillingError {
  let kind: BillingErrorCode = 'unknown'
  if (code === 'billing.unauthenticated' || status === 401) kind = 'unauthenticated'
  else if (code === 'billing.forbidden' || status === 403) kind = 'forbidden'
  else if (status === 404 || code === 'billing.route') kind = 'not_found'
  else if (status === 409) kind = 'conflict'
  else if (code === 'billing.unavailable' || status === 503) kind = 'unavailable'
  else if (
    code === 'billing.body' ||
    code === 'billing.action' ||
    code === 'billing.day' ||
    status === 400
  ) {
    kind = 'invalid'
  }
  return { kind, status, code, message }
}

function normalize(err: unknown): BillingError {
  if (err instanceof HttpError) return classify(err.code ?? '', err.status, err.message)
  if (err instanceof Error && err.name === 'AbortError') {
    return { kind: 'aborted', status: 0, code: '', message: err.message }
  }
  return {
    kind: 'network',
    status: 0,
    code: '',
    message: err instanceof Error ? err.message : String(err),
  }
}

export function createBillingAdapter(deps: BillingAdapterDeps): BillingAdapter {
  const baseUrl = deps.baseUrl ?? ''
  const fetchImpl = deps.fetchImpl

  const run = <T>(fn: () => Promise<T>): Promise<T> =>
    fn().catch((err) => {
      throw normalize(err)
    })

  const send = <T>(
    method: 'GET' | 'POST',
    path: string,
    body?: unknown,
    signal?: AbortSignal,
  ): Promise<T> =>
    run(() =>
      requestJson<T>(
        joinUrl(baseUrl, path),
        {
          method,
          credentials: 'include',
          ...(body === undefined
            ? {}
            : { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
          signal,
        },
        fetchImpl,
      ),
    )

  return {
    async getAccount(userId, signal) {
      const qs = userId ? `?user_id=${encodeURIComponent(userId)}` : ''
      const res = await send<{ account: BillingAccount }>('GET', `/billing/account${qs}`, undefined, signal)
      return res.account
    },
    async redeem(code, signal) {
      const res = await send<{ account: BillingAccount }>('POST', '/billing/redeem', { code }, signal)
      return res.account
    },
    listLedger(query = {}, signal) {
      const params = new URLSearchParams()
      if (query.user_id) params.set('user_id', query.user_id)
      if (query.entry_type) params.set('entry_type', query.entry_type)
      if (query.limit !== undefined) params.set('limit', String(query.limit))
      if (query.offset !== undefined) params.set('offset', String(query.offset))
      const qs = params.toString()
      return send<BillingLedgerResponse>('GET', `/billing/ledger${qs ? `?${qs}` : ''}`, undefined, signal)
    },
    bindReferral: (code, signal) =>
      send<{ referrer_user_id: string }>('POST', '/billing/referral/bind', { code }, signal),
    async grant(req, signal) {
      const res = await send<{ account: BillingAccount }>('POST', '/billing/admin/grant', req, signal)
      return res.account
    },
    async createRedeemBatch(req, signal) {
      const res = await send<{ batch: BillingRedeemBatch }>(
        'POST',
        '/billing/admin/redeem-batches',
        req,
        signal,
      )
      return res.batch
    },
    executeOrderAction: (req, signal) => send<BillingOrder>('POST', '/billing/orders', req, signal),
    getOrder: (id, signal) =>
      send<BillingOrder>('GET', `/billing/orders/${encodeURIComponent(id)}`, undefined, signal),
    async exportReconciliationCsv(day, signal) {
      return run(async () => {
        const response = await fetchImpl(
          joinUrl(baseUrl, `/billing/recon/export?day=${encodeURIComponent(day)}`),
          { method: 'GET', credentials: 'include', signal },
        )
        const text = await response.text()
        if (!response.ok) {
          let code = ''
          let message = `HTTP ${response.status}`
          try {
            const parsed = JSON.parse(text) as { code?: unknown; message?: unknown }
            if (typeof parsed.code === 'string') code = parsed.code
            if (typeof parsed.message === 'string') message = parsed.message
          } catch {
            // keep default message
          }
          throw classify(code, response.status, message)
        }
        return text
      })
    },
  }
}

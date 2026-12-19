import { HttpError, requestJson, type FetchLike } from '@/foundation/http'
import type {
  AuditEntry,
  AuditError,
  AuditErrorCode,
  AuditListResponse,
  AuditQuery,
} from './contracts'
import type { AuditPort } from './ports'

export interface AuditAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

export interface AuditAdapter extends AuditPort {}

function joinUrl(baseUrl: string, path: string): string {
  return `${baseUrl.replace(/\/$/, '')}${path}`
}

function classify(code: string, status: number, message: string): AuditError {
  let kind: AuditErrorCode = 'unknown'
  if (code === 'audit.forbidden' || status === 403) kind = 'forbidden'
  else if (code === 'audit.method' || status === 405) kind = 'method'
  else if (code === 'audit.unavailable' || status === 503) kind = 'unavailable'
  else if (
    code === 'audit.limit' ||
    code === 'audit.offset' ||
    code === 'audit.body' ||
    code === 'audit.invalid_request' ||
    status === 400
  ) {
    kind = 'invalid'
  }
  return { kind, status, code, message }
}

function normalize(err: unknown): AuditError {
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

export function createAuditAdapter(deps: AuditAdapterDeps): AuditAdapter {
  const baseUrl = deps.baseUrl ?? ''
  const fetchImpl = deps.fetchImpl

  const run = <T>(fn: () => Promise<T>): Promise<T> =>
    fn().catch((err) => {
      throw normalize(err)
    })

  return {
    list(query = {}, signal) {
      const params = new URLSearchParams()
      if (query.actor_user_id) params.set('actor_user_id', query.actor_user_id)
      if (query.action) params.set('action', query.action)
      if (query.target_type) params.set('target_type', query.target_type)
      if (query.target_id) params.set('target_id', query.target_id)
      if (query.limit !== undefined) params.set('limit', String(query.limit))
      if (query.offset !== undefined) params.set('offset', String(query.offset))
      const qs = params.toString()
      return run(() =>
        requestJson<AuditListResponse>(
          joinUrl(baseUrl, `/admin/audit${qs ? `?${qs}` : ''}`),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        ),
      )
    },
    record: (entry, signal) =>
      run(() =>
        requestJson<{ status: string }>(
          joinUrl(baseUrl, '/admin/audit'),
          {
            method: 'POST',
            credentials: 'include',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(entry),
            signal,
          },
          fetchImpl,
        ),
      ),
  }
}

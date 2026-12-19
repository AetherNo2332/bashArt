import { HttpError, requestJson, type FetchLike } from '@/foundation/http'
import type {
  LogicalModel,
  LogicalModelDetail,
  LogicalModelError,
  LogicalModelErrorCode,
  LogicalModelPriceSKU,
  LogicalModelRevision,
  LogicalModelRoute,
  UserGroup,
} from './contracts'
import type { LogicalModelAdminPort, LogicalModelCatalogPort } from './ports'

export interface LogicalModelAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

export interface LogicalModelAdapter extends LogicalModelCatalogPort, LogicalModelAdminPort {}

function joinUrl(baseUrl: string, path: string): string {
  return `${baseUrl.replace(/\/$/, '')}${path}`
}

function classify(code: string, status: number, message: string): LogicalModelError {
  let kind: LogicalModelErrorCode = 'unknown'
  if (code === 'logicalmodel.not_found' || status === 404) kind = 'not_found'
  else if (code === 'logicalmodel.forbidden' || status === 403) kind = 'forbidden'
  else if (code === 'logicalmodel.body' || code === 'logicalmodel.json' || status === 400) kind = 'invalid'
  return { kind, status, code, message }
}

function normalize(err: unknown): LogicalModelError {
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

export function createLogicalModelAdapter(deps: LogicalModelAdapterDeps): LogicalModelAdapter {
  const baseUrl = deps.baseUrl ?? ''
  const fetchImpl = deps.fetchImpl

  const run = <T>(fn: () => Promise<T>): Promise<T> =>
    fn().catch((err) => {
      throw normalize(err)
    })

  const get = <T>(path: string, signal?: AbortSignal): Promise<T> =>
    run(() =>
      requestJson<T>(
        joinUrl(baseUrl, path),
        { method: 'GET', credentials: 'include', signal },
        fetchImpl,
      ),
    )

  const send = <T>(
    method: 'POST' | 'PUT' | 'DELETE',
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
    listModels: (signal) => get<LogicalModel[]>('/api/models', signal),
    getModel: (code, signal) => get<LogicalModelDetail>(`/api/models/${encodeURIComponent(code)}`, signal),
    createModel: (model, signal) => send<LogicalModel>('POST', '/admin/logical-models', model, signal),
    updateModel: (id, model, signal) =>
      send<LogicalModel>('PUT', `/admin/logical-models/${encodeURIComponent(id)}`, model, signal),
    archiveModel: (id, signal) =>
      send<{ status: string }>('DELETE', `/admin/logical-models/${encodeURIComponent(id)}`, undefined, signal),
    createRevision: (id, req, signal) =>
      send<LogicalModelRevision>(
        'POST',
        `/admin/logical-models/${encodeURIComponent(id)}/revisions`,
        req,
        signal,
      ),
    createRoute: (route, signal) => send<LogicalModelRoute>('POST', '/admin/logical-routes', route, signal),
    deleteRoute: (id, signal) =>
      send<{ status: string }>('DELETE', `/admin/logical-routes/${encodeURIComponent(id)}`, undefined, signal),
    createPriceSKU: (sku, signal) =>
      send<LogicalModelPriceSKU>('POST', '/admin/logical-price-skus', sku, signal),
    deletePriceSKU: (id, signal) =>
      send<{ status: string }>(
        'DELETE',
        `/admin/logical-price-skus/${encodeURIComponent(id)}`,
        undefined,
        signal,
      ),
    createUserGroup: (group, signal) => send<UserGroup>('POST', '/admin/user-groups', group, signal),
    updateUserGroup: (id, group, signal) =>
      send<UserGroup>('PUT', `/admin/user-groups/${encodeURIComponent(id)}`, group, signal),
    deleteUserGroup: (id, signal) =>
      send<{ status: string }>('DELETE', `/admin/user-groups/${encodeURIComponent(id)}`, undefined, signal),
    setUserGroupChannels: (id, channelIds, signal) =>
      send<UserGroup>(
        'PUT',
        `/admin/user-groups/${encodeURIComponent(id)}/channels`,
        { channel_ids: channelIds },
        signal,
      ),
  }
}

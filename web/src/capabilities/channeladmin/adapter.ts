import { HttpError, requestJson, type FetchLike } from '@/foundation/http'
import type {
  Channel,
  ChannelAdminError,
  ChannelAdminErrorCode,
  ChannelModel,
  ChannelWrite,
  PriceTier,
} from './contracts'
import type { ChannelAdminPort } from './ports'

export interface ChannelAdminAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

export interface ChannelAdminAdapter extends ChannelAdminPort {}

function joinUrl(baseUrl: string, path: string): string {
  return `${baseUrl.replace(/\/$/, '')}${path}`
}

function classify(code: string, status: number, message: string): ChannelAdminError {
  let kind: ChannelAdminErrorCode = 'unknown'
  if (code === 'channeladmin.forbidden' || status === 403) kind = 'forbidden'
  else if (code === 'channeladmin.not_found' || status === 404) kind = 'not_found'
  else if (code === 'channeladmin.method' || status === 405) kind = 'method'
  else if (code === 'channeladmin.body' || code === 'channeladmin.json' || status === 400) kind = 'invalid'
  return { kind, status, code, message }
}

function normalize(err: unknown): ChannelAdminError {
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

export function createChannelAdminAdapter(deps: ChannelAdminAdapterDeps): ChannelAdminAdapter {
  const baseUrl = deps.baseUrl ?? ''
  const fetchImpl = deps.fetchImpl

  const run = <T>(fn: () => Promise<T>): Promise<T> =>
    fn().catch((err) => {
      throw normalize(err)
    })

  const send = <T>(
    method: 'GET' | 'POST' | 'PUT' | 'DELETE',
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
    listChannels(includeDisabled = false, signal) {
      const qs = includeDisabled ? '?include_disabled=true' : ''
      return send<Channel[]>('GET', `/admin/channels${qs}`, undefined, signal)
    },
    createChannel: (channel: ChannelWrite, signal) =>
      send<Channel>('POST', '/admin/channels', channel, signal),
    updateChannel: (id, channel: ChannelWrite, signal) =>
      send<Channel>('PUT', `/admin/channels/${encodeURIComponent(id)}`, channel, signal),
    deleteChannel: (id, signal) =>
      send<{ status: string }>('DELETE', `/admin/channels/${encodeURIComponent(id)}`, undefined, signal),
    setConcurrencyLimit: (id, limit, signal) =>
      send<Channel>('PUT', `/admin/channels/${encodeURIComponent(id)}/concurrency`, { limit }, signal),
    createChannelModel: (model: ChannelModel, signal) =>
      send<ChannelModel>('POST', '/admin/channel-models', model, signal),
    deleteChannelModel: (id, signal) =>
      send<{ status: string }>('DELETE', `/admin/channel-models/${encodeURIComponent(id)}`, undefined, signal),
    createPriceTier: (tier: PriceTier, signal) =>
      send<PriceTier>('POST', '/admin/price-tiers', tier, signal),
    deletePriceTier: (id, signal) =>
      send<{ status: string }>('DELETE', `/admin/price-tiers/${encodeURIComponent(id)}`, undefined, signal),
  }
}

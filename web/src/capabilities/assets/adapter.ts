/**
 * assets 能力包真实 HTTP 适配器。
 *
 * 职责边界：
 * - 调后端 `/assets/*` 端点，做 wire DTO ↔ 端口类型、错误分类翻译；
 * - 不在包内重写后端业务规则：不判权限、不算额度、不造资源 URL 签名、不做幂等键、
 *   不复制后端探测 / 目录规则；
 * - 会话 Cookie 由 HttpOnly 头维持，所有请求 `credentials: 'include'`；
 * - AbortSignal 原样透传给注入的 fetch 实现，取消语义保留。
 *
 * wire 风险：后端 api DTO 缺 json tag，响应嵌套对象为 PascalCase（见 `contracts.ts`）；
 * 适配器按该现状解析，后端补 tag 后需同步映射。
 */

import { HttpError, requestJson, type FetchLike } from '@/foundation/http'
import type {
  AddRepresentationRequest,
  AddVersionRequest,
  AdminDeleteResult,
  AdminResourceFilter,
  AdminResourcePage,
  AdminStorageProbe,
  AdminStorageStats,
  AssetsAsset,
  AssetsAssetFolder,
  AssetsAssetRepresentation,
  AssetsAssetVersion,
  AssetsChunkState,
  AssetsDeleteResult,
  AssetsDescriptor,
  AssetsError,
  AssetsErrorCode,
  AssetsProbeInfo,
  AssetsQuotaStatus,
  AssetsReservation,
  AssetsResolvedURL,
  AssetsResource,
  CompleteUploadRequest,
  CreateAssetRequest,
  CreateFolderRequest,
  RegisterResourceRequest,
  ReserveUploadRequest,
} from './contracts'
import type {
  AssetAdminPort,
  AssetCatalogPort,
  AssetIngestPort,
  AssetProbePort,
  AssetQuotaPort,
  AssetResourcePort,
} from './ports'

/** 适配器装配依赖：baseUrl 由 app 注入（如 `VITE_API_BASE ?? '/api'`），fetch 实现可伪造。 */
export interface AssetsAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

/** 适配器聚合六条轴端口；app 可按需取其中任一轴注入。 */
export interface AssetsAdapter
  extends AssetQuotaPort,
    AssetResourcePort,
    AssetIngestPort,
    AssetCatalogPort,
    AssetProbePort,
    AssetAdminPort {}

function joinUrl(baseUrl: string, path: string): string {
  const base = baseUrl.replace(/\/$/, '')
  return `${base}${path}`
}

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
function classify(code: string, status: number, message: string): AssetsError {
  let kind: AssetsErrorCode
  switch (code) {
    case 'assets.invalid_input':
      kind = 'invalid'
      break
    case 'assets.invalid_request':
      kind = 'invalid_request'
      break
    case 'assets.unauthenticated':
      kind = 'unauthenticated'
      break
    case 'assets.forbidden':
      kind = 'forbidden'
      break
    case 'assets.not_found':
      kind = 'not_found'
      break
    case 'assets.route':
      kind = 'route'
      break
    case 'assets.referenced':
      kind = 'referenced'
      break
    case 'assets.too_many_sessions':
      kind = 'too_many_sessions'
      break
    case 'assets.over_limit':
      kind = 'over_limit'
      break
    case 'assets.unavailable':
    case 'assets.quota_unavailable':
      kind = 'unavailable'
      break
    case 'assets.method':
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
          kind = 'not_found'
          break
        case 405:
          kind = 'method'
          break
        case 409:
          kind = 'referenced'
          break
        case 429:
          kind = 'too_many_sessions'
          break
        case 507:
          kind = 'over_limit'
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
function isAssetsError(err: unknown): err is AssetsError {
  return (
    typeof err === 'object' &&
    err !== null &&
    typeof (err as AssetsError).kind === 'string' &&
    typeof (err as AssetsError).status === 'number' &&
    typeof (err as AssetsError).code === 'string'
  )
}

/** 把底层错误归一为分类化 AssetsError；网络失败 / abort 分别保留语义。 */
function normalize(err: unknown): AssetsError {
  if (isAssetsError(err)) return err
  if (err instanceof HttpError) {
    return classify(err.code ?? '', err.status, err.message)
  }
  if (err instanceof Error && err.name === 'AbortError') {
    return { kind: 'aborted', status: 0, code: '', message: err.message }
  }
  const message = err instanceof Error ? err.message : String(err)
  return { kind: 'network', status: 0, code: '', message }
}

function query(params: Record<string, string>): string {
  const search = new URLSearchParams(
    Object.entries(params).filter(([, value]) => value !== ''),
  )
  const encoded = search.toString()
  return encoded === '' ? '' : `?${encoded}`
}

/** 管理面筛选条件 → query 参数；缺省 / 空值不带入。 */
function filterParams(filter?: AdminResourceFilter): Record<string, string> {
  const params: Record<string, string> = {}
  if (filter?.user_id) params.user_id = filter.user_id
  if (filter?.keyword) params.keyword = filter.keyword
  if (filter?.kind) params.kind = filter.kind
  if (filter?.location) params.location = filter.location
  if (filter?.page !== undefined) params.page = String(filter.page)
  if (filter?.page_size !== undefined) params.page_size = String(filter.page_size)
  return params
}

export function createAssetsAdapter(deps: AssetsAdapterDeps): AssetsAdapter {
  const fetchImpl = deps.fetchImpl
  const baseUrl = deps.baseUrl ?? ''

  async function getJson<T>(path: string, signal?: AbortSignal): Promise<T> {
    return requestJson<T>(joinUrl(baseUrl, path), { method: 'GET', credentials: 'include', signal }, fetchImpl)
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

  /** 原始字节 POST：响应体外层包装键为 `wrapper`，解包后返回 DTO。 */
  async function postRaw<T>(
    path: string,
    body: Uint8Array,
    wrapper: keyof RawWrapper,
    signal?: AbortSignal,
  ): Promise<T> {
    const response = await fetchImpl(joinUrl(baseUrl, path), {
      method: 'POST',
      headers: { 'Content-Type': 'application/octet-stream' },
      credentials: 'include',
      body: body as BodyInit,
      signal,
    })
    if (!response.ok) {
      const text = await response.text()
      const { code, message } = readErrorBody(response.status, text)
      throw classify(code, response.status, message)
    }
    const text = await response.text()
    const parsed = JSON.parse(text) as Record<string, unknown>
    return parsed[wrapper] as T
  }


  const adapter: AssetsAdapter = {
    async status(signal) {
      const body = await getJson<{ quota: AssetsQuotaStatus }>('/assets/quota', signal)
      return body.quota
    },

    async resolve(resourceId, mode, signal) {
      const q = query({ resource_id: resourceId, mode })
      return getJson<AssetsResolvedURL>(`/assets/resolve${q}`, signal)
    },

    async resolveDescriptor(token, signal) {
      const q = query({ d: token })
      const body = await getJson<{ descriptor: AssetsDescriptor }>(`/assets/resolve${q}`, signal)
      return body.descriptor
    },

    async remove(resourceId, signal) {
      const response = await fetchImpl(joinUrl(baseUrl, `/assets/resources/${encodeURIComponent(resourceId)}`), {
        method: 'DELETE',
        credentials: 'include',
        signal,
      })
      if (!response.ok) {
        const text = await response.text()
        const { code, message } = readErrorBody(response.status, text)
        throw classify(code, response.status, message)
      }
      const body = (await response.json()) as { result: AssetsDeleteResult }
      return body.result
    },

    async releaseUpload(uploadKey, signal) {
      const response = await fetchImpl(
        joinUrl(baseUrl, `/assets/uploads/${encodeURIComponent(uploadKey)}`),
        { method: 'DELETE', credentials: 'include', signal },
      )
      if (!response.ok) {
        const text = await response.text()
        const { code, message } = readErrorBody(response.status, text)
        throw classify(code, response.status, message)
      }
    },

    async reserve(req, signal) {
      const body = await postJson<{ reservation: AssetsReservation }>('/assets/uploads/reserve', req, signal)
      return body.reservation
    },

    async uploadChunk(req, index, body, signal) {
      const q = query({
        upload_key: req.uploadKey,
        index: String(index),
        total_size: String(req.totalSize),
      })
      return postRaw<AssetsChunkState>(`/assets/uploads/chunk${q}`, body, 'session', signal)
    },

    async complete(req, signal) {
      const body = await postJson<{ resource: AssetsResource }>('/assets/uploads/complete', req, signal)
      return body.resource
    },

    async register(req, signal) {
      const body = await postJson<{ resource: AssetsResource }>('/assets/register', req, signal)
      return body.resource
    },

    async createFolder(req, signal) {
      const body = await postJson<{ folder: AssetsAssetFolder }>('/assets/catalog/folders', req, signal)
      return body.folder
    },

    async createAsset(req, signal) {
      const body = await postJson<{ asset: AssetsAsset }>('/assets/catalog/assets', req, signal)
      return body.asset
    },

    async getAsset(assetId, signal) {
      const body = await getJson<{ asset: AssetsAsset }>(
        `/assets/catalog/assets/${encodeURIComponent(assetId)}`,
        signal,
      )
      return body.asset
    },

    async addVersion(assetId, req, signal) {
      const body = await postJson<{ version: AssetsAssetVersion }>(
        `/assets/catalog/assets/${encodeURIComponent(assetId)}/versions`,
        req,
        signal,
      )
      return body.version
    },

    async pinVersion(assetId, version, signal) {
      const body = await getJson<{ version: AssetsAssetVersion }>(
        `/assets/catalog/assets/${encodeURIComponent(assetId)}/versions/${encodeURIComponent(String(version))}`,
        signal,
      )
      return body.version
    },

    async addRepresentation(versionId, req, signal) {
      const body = await postJson<{ representation: AssetsAssetRepresentation }>(
        `/assets/catalog/versions/${encodeURIComponent(versionId)}/representations`,
        req,
        signal,
      )
      return body.representation
    },

    probe(body, signal) {
      return postRaw<AssetsProbeInfo>('/assets/probe', body, 'probe', signal)
    },

    async listResources(filter, signal) {
      const q = query(filterParams(filter))
      return getJson<AdminResourcePage>(`/assets/admin/resources${q}`, signal)
    },

    async storageStats(signal) {
      const body = await getJson<{ stats: AdminStorageStats }>(
        '/assets/admin/resources/stats',
        signal,
      )
      return body.stats
    },

    async deleteResources(ids, signal) {
      const body = await postJson<{ result: AdminDeleteResult }>(
        '/assets/admin/resources/delete',
        { resource_ids: ids },
        signal,
      )
      return body.result
    },

    async testPlatformStorage(signal) {
      const body = await postJson<{ probe: AdminStorageProbe }>(
        '/assets/admin/storage/test',
        {},
        signal,
      )
      return body.probe
    },

    async readResourceFile(resourceId, signal) {
      const response = await fetchImpl(
        joinUrl(baseUrl, `/assets/admin/resources/${encodeURIComponent(resourceId)}/file`),
        { credentials: 'include', signal },
      )
      if (!response.ok) {
        const text = await response.text()
        const { code, message } = readErrorBody(response.status, text)
        throw classify(code, response.status, message)
      }
      return response.blob()
    },
  }

  return wrap(adapter)
}

/** 原始字节响应允许的外层包装键。 */
type RawWrapper = {
  session: AssetsChunkState
  probe: AssetsProbeInfo
}

function wrap(adapter: AssetsAdapter): AssetsAdapter {
  const run = <T>(fn: () => Promise<T>): Promise<T> =>
    fn().catch((err) => {
      throw normalize(err)
    })
  return {
    status: (signal) => run(() => adapter.status(signal)),
    resolve: (resourceId, mode, signal) => run(() => adapter.resolve(resourceId, mode, signal)),
    resolveDescriptor: (token, signal) => run(() => adapter.resolveDescriptor(token, signal)),
    remove: (resourceId, signal) => run(() => adapter.remove(resourceId, signal)),
    releaseUpload: (uploadKey, signal) => run(() => adapter.releaseUpload(uploadKey, signal)),
    reserve: (req, signal) => run(() => adapter.reserve(req, signal)),
    uploadChunk: (req, index, body, signal) => run(() => adapter.uploadChunk(req, index, body, signal)),
    complete: (req, signal) => run(() => adapter.complete(req, signal)),
    register: (req, signal) => run(() => adapter.register(req, signal)),
    createFolder: (req, signal) => run(() => adapter.createFolder(req, signal)),
    createAsset: (req, signal) => run(() => adapter.createAsset(req, signal)),
    getAsset: (assetId, signal) => run(() => adapter.getAsset(assetId, signal)),
    addVersion: (assetId, req, signal) => run(() => adapter.addVersion(assetId, req, signal)),
    pinVersion: (assetId, version, signal) => run(() => adapter.pinVersion(assetId, version)),
    addRepresentation: (versionId, req, signal) =>
      run(() => adapter.addRepresentation(versionId, req, signal)),
    probe: (body, signal) => run(() => adapter.probe(body, signal)),
    listResources: (filter, signal) => run(() => adapter.listResources(filter, signal)),
    storageStats: (signal) => run(() => adapter.storageStats(signal)),
    deleteResources: (ids, signal) => run(() => adapter.deleteResources(ids, signal)),
    testPlatformStorage: (signal) => run(() => adapter.testPlatformStorage(signal)),
    readResourceFile: (resourceId, signal) => run(() => adapter.readResourceFile(resourceId, signal)),
  }
}

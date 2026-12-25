/**
 * assets 能力包真实 HTTP 适配器。
 *
 * 职责边界：
 * - 调后端 `/assets/*` 端点（含管理员策略面 `/assets/admin/policy*`），做 wire DTO ↔ 端口类型、
 *   错误分类翻译；
 * - 不在包内重写后端业务规则：不判权限、不算额度、不造资源 URL 签名、不做幂等键、
 *   不复制后端探测 / 目录规则、不重写策略默认值与区间归一（`recycle_bin_retention_days`
 *   缺失/NULL 由后端按默认填充）；
 * - 会话 Cookie 由 HttpOnly 头维持，所有请求 `credentials: 'include'`；
 * - AbortSignal 原样透传给注入的 fetch 实现，取消语义保留。
 *
 * wire 风险：后端 api DTO 缺 json tag，响应嵌套对象为 PascalCase（见 `contracts.ts`）；
 * 适配器按该现状解析，后端补 tag 后需同步映射。
 */

import { HttpError, joinUrl, requestJson, type FetchLike } from '@/foundation/http'
import type {
  AddRepresentationRequest,
  AddVersionRequest,
  AdminDeleteResult,
  AdminDeletionJobPage,
  AdminJobFilter,
  AdminOffloadJobPage,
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
  AssetsFolderFilter,
  AssetsFolderPage,
  AssetsProbeInfo,
  AssetsResourceFilter,
  AssetsResourcePage,
  AssetsResourceScope,
  AssetsReservation,
  AssetsRestoreResult,
  AssetsResolvedURL,
  AssetsResource,
  AssetsTrashResult,
  CompleteUploadRequest,
  CreateAssetRequest,
  CreateFolderRequest,
  RegisterResourceRequest,
  ReserveUploadRequest,
  SaveUserOSSRequest,
  UserOSSConfig,
  UserOSSSettingsView,
  UserOSSTestResult,
} from './contracts'
import type {
  AssetAdminPort,
  AssetCatalogPort,
  AssetFolderListPort,
  AssetIngestPort,
  AssetProbePort,
  AssetRecycleBinPort,
  AssetResourceListPort,
  AssetResourcePort,
  AssetScopePort,
  AssetsPolicyAdminPort,
  UserOSSSettingsPort,
} from './ports'
import type {
  AssetsPolicy,
  AssetsPolicyEnvelopeWire,
  AssetsPolicySnapshot,
  AssetsPolicyWire,
} from './policy'

/** 适配器装配依赖：baseUrl 由 app 注入（如 `VITE_API_BASE ?? '/api'`），fetch 实现可伪造。 */
export interface AssetsAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

/** 适配器聚合全部能力轴端口；app 可按需取其中任一轴注入。 */
export interface AssetsAdapter
  extends AssetResourcePort,
    AssetResourceListPort,
    AssetRecycleBinPort,
    AssetFolderListPort,
    AssetScopePort,
    AssetIngestPort,
    AssetCatalogPort,
    AssetProbePort,
    AssetAdminPort,
    AssetsPolicyAdminPort,
    UserOSSSettingsPort {}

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
    case 'assets.revision_conflict':
      kind = 'conflict'
      break
    case 'assets.invalid_policy':
      kind = 'invalid'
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

/** 客户端可判定的非法过滤组合（后端 query 槽位无法表达）；不静默丢条件。 */
function invalidFilter(message: string): AssetsError {
  return { kind: 'invalid', status: 400, code: 'assets.invalid_input', message }
}

/**
 * 策略文档 wire → 能力包投影。
 * 可空叶子 `recycle_bin_retention_days` 缺失（后端 `omitempty`）/ `null` 都归一为 `null`，
 * 表示「不下发该叶子，由后端按内置默认值填充」；显式 `0` 原样保留。
 */
function policyFromWire(wire: AssetsPolicyWire): AssetsPolicy {
  return {
    transferTimeoutSeconds: wire.transfer_timeout_seconds,
    accessUrlTtlSeconds: wire.access_url_ttl_seconds,
    providerAccessUrlTtlSeconds: wire.provider_access_url_ttl_seconds,
    nonSeekableBufferMb: wire.non_seekable_buffer_mb,
    errorBodyKb: wire.error_body_kb,
    recycleBinRetentionDays: wire.recycle_bin_retention_days ?? null,
  }
}

/**
 * 策略投影 → wire snake_case 体。
 * 可空叶子以 `null` 显式下发：后端 `*int` 把它解码为 nil，与省略该键同义（用内置默认），
 * 显式 `0` 原样保留（后端语义「永不清理」）；五个数值叶子不做前端归一。
 */
function policyToWire(policy: AssetsPolicy): AssetsPolicyWire {
  return {
    transfer_timeout_seconds: policy.transferTimeoutSeconds,
    access_url_ttl_seconds: policy.accessUrlTtlSeconds,
    provider_access_url_ttl_seconds: policy.providerAccessUrlTtlSeconds,
    non_seekable_buffer_mb: policy.nonSeekableBufferMb,
    error_body_kb: policy.errorBodyKb,
    recycle_bin_retention_days: policy.recycleBinRetentionDays,
  }
}

/** 策略信封 wire（`{ policy, revision }`）→ 快照投影。 */
function policySnapshotFromWire(wire: AssetsPolicyEnvelopeWire): AssetsPolicySnapshot {
  return { policy: policyFromWire(wire.policy), revision: wire.revision }
}

/**
 * 资源筛选 → query 参数；调用方路由与管理面共用同一解析器。
 * 顺序与后端解析字段一致：user_id → keyword → kind → location → state → trashed →
 * project_id → canvas_id → scope_type/scope_id → sort → page → page_size。
 *
 * 后端 query 只有 project_id / canvas_id / scope_type+scope_id 三个 scope 槽位：
 * - `scopes` 里的 project / canvas 映射到对应槽位；
 * - 其余类型只能表达一个，多于一个不同类型或与直接字段冲突时抛 invalid；
 * - 直接字段与 scopes 的同一槽位值一致时去重，不一致时抛 invalid。
 */
function resourceFilterParams(filter?: AssetsResourceFilter): Record<string, string> {
  const params: Record<string, string> = {}
  if (!filter) return params
  const adminUser = (filter as AdminResourceFilter).user_id
  if (adminUser) params.user_id = adminUser
  if (filter?.keyword) params.keyword = filter.keyword
  if (filter?.kind) params.kind = filter.kind
  if (filter?.location) params.location = filter.location
  if (filter?.state) params.state = filter.state
  if (filter?.trashed !== undefined) params.trashed = filter.trashed ? 'true' : 'false'
  const adminProvider = (filter as AdminResourceFilter).provider
  if (adminProvider) params.provider = adminProvider
  const adminBucket = (filter as AdminResourceFilter).bucket
  if (adminBucket) params.bucket = adminBucket
  const adminStatus = (filter as AdminResourceFilter).status
  if (adminStatus) params.status = adminStatus
  if (filter?.project_id) params.project_id = filter.project_id
  if (filter?.canvas_id) params.canvas_id = filter.canvas_id
  if (filter?.scope_type) params.scope_type = filter.scope_type
  if (filter?.scope_id) params.scope_id = filter.scope_id
  const scopes = (filter as AdminResourceFilter).scopes
  if (scopes !== undefined && scopes.length > 0) {
    for (const scope of scopes) {
      const type = scope.Type.trim()
      const id = scope.ID.trim()
      if (type === '' || id === '') {
        throw invalidFilter('scope Type and ID must both be non-empty')
      }
      if (type === 'project' || type === 'canvas') {
        const key = type === 'project' ? 'project_id' : 'canvas_id'
        const existing = params[key]
        if (existing !== undefined && existing !== id) {
          throw invalidFilter(`conflicting ${type} scope: ${existing} vs ${id}`)
        }
        params[key] = id
        continue
      }
      const existingType = params.scope_type
      const existingID = params.scope_id
      if (existingType !== undefined || existingID !== undefined) {
        if (existingType !== type || existingID !== id) {
          throw invalidFilter(
            `the backend accepts at most one non-project/canvas scope (got ${existingType}/${existingID} and ${type}/${id})`,
          )
        }
        continue
      }
      params.scope_type = type
      params.scope_id = id
    }
  }
  // 直接字段只给了一半时仍按原样发送，让后端返回统一 invalid_input（不吞掉错误）。
  if (filter?.sort) params.sort = filter.sort
  if (filter?.page !== undefined) params.page = String(filter.page)
  if (filter?.page_size !== undefined) params.page_size = String(filter.page_size)
  return params
}

/** outbox 作业筛选 → query 参数；`status` 空串匹配全部，分页缺省由后端兜底。 */
function jobFilterParams(filter?: AdminJobFilter): Record<string, string> {
  const params: Record<string, string> = {}
  if (!filter) return params
  if (filter.status) params.status = filter.status
  if (filter.page !== undefined) params.page = String(filter.page)
  if (filter.page_size !== undefined) params.page_size = String(filter.page_size)
  return params
}

/** 目录文件夹筛选 → query 参数；缺省 / 空值不带入。 */
function folderFilterParams(filter?: AssetsFolderFilter): Record<string, string> {
  const params: Record<string, string> = {}
  if (!filter) return params
  if (filter.parent_id) params.parent_id = filter.parent_id
  if (filter.root !== undefined) params.root = filter.root ? 'true' : 'false'
  if (filter.keyword) params.keyword = filter.keyword
  if (filter.sort) params.sort = filter.sort
  if (filter.page !== undefined) params.page = String(filter.page)
  if (filter.page_size !== undefined) params.page_size = String(filter.page_size)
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

  /** 带 JSON body 的 DELETE（`POST|DELETE /assets/resources/purge` 的配额豁免通道）。 */
  async function deleteJson<T>(path: string, body: unknown, signal?: AbortSignal): Promise<T> {
    return requestJson<T>(
      joinUrl(baseUrl, path),
      {
        method: 'DELETE',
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

    async listOwnResources(filter, signal) {
      const q = query(resourceFilterParams(filter))
      return getJson<AssetsResourcePage>(`/assets/resources${q}`, signal)
    },

    async listTrash(filter, signal) {
      const q = query(resourceFilterParams(filter))
      return getJson<AssetsResourcePage>(`/assets/trash${q}`, signal)
    },

    async trash(resourceIds, signal) {
      const body = await postJson<{ result: AssetsTrashResult }>(
        '/assets/resources/trash',
        { resource_ids: resourceIds },
        signal,
      )
      return body.result
    },

    async restore(resourceIds, signal) {
      const body = await postJson<{ result: AssetsRestoreResult }>(
        '/assets/resources/restore',
        { resource_ids: resourceIds },
        signal,
      )
      return body.result
    },

    async purge(resourceIds, signal) {
      // DELETE 是配额守卫的显式豁免：宽限期已过的账号仍能彻底删除并回收配额。
      const body = await deleteJson<{ result: AssetsDeleteResult }>(
        '/assets/resources/purge',
        { resource_ids: resourceIds },
        signal,
      )
      return body.result
    },

    async listFolders(filter, signal) {
      const q = query(folderFilterParams(filter))
      return getJson<AssetsFolderPage>(`/assets/catalog/folders${q}`, signal)
    },

    async bindScope(resourceId, scope, signal) {
      const body = await postJson<{ scope: AssetsResourceScope }>(
        `/assets/resources/${encodeURIComponent(resourceId)}/scopes`,
        { scope_type: scope.Type, scope_id: scope.ID },
        signal,
      )
      return body.scope
    },

    async unbindScope(resourceId, scope, signal) {
      const q = query({ scope_type: scope.Type, scope_id: scope.ID })
      await requestJson<null>(
        joinUrl(baseUrl, `/assets/resources/${encodeURIComponent(resourceId)}/scopes${q}`),
        { method: 'DELETE', credentials: 'include', signal },
        fetchImpl,
      )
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
      const q = query(resourceFilterParams(filter))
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

    async listOffloadJobs(filter, signal) {
      const q = query(jobFilterParams(filter))
      return getJson<AdminOffloadJobPage>(`/assets/admin/offload-jobs${q}`, signal)
    },

    async listDeletionJobs(filter, signal) {
      const q = query(jobFilterParams(filter))
      return getJson<AdminDeletionJobPage>(`/assets/admin/deletion-jobs${q}`, signal)
    },

    async getPolicy(signal) {
      const wire = await getJson<AssetsPolicyEnvelopeWire>('/assets/admin/policy', signal)
      return policySnapshotFromWire(wire)
    },

    async savePolicy(draft, expectedRevision, signal) {
      const wire = await putJson<AssetsPolicyEnvelopeWire>(
        '/assets/admin/policy',
        { policy: policyToWire(draft), expected_revision: expectedRevision },
        signal,
      )
      return policySnapshotFromWire(wire)
    },

    async resetPolicy(expectedRevision, signal) {
      const wire = await postJson<AssetsPolicyEnvelopeWire>(
        '/assets/admin/policy/reset',
        { expected_revision: expectedRevision },
        signal,
      )
      return policySnapshotFromWire(wire)
    },

    async getSettings(signal) {
      const body = await getJson<{ settings: UserOSSSettingsView }>(
        '/assets/settings/oss',
        signal,
      )
      return body.settings
    },

    async saveSettings(req, signal) {
      const body = await putJson<{ settings: UserOSSConfig }>(
        '/assets/settings/oss',
        req,
        signal,
      )
      return body.settings
    },

    async testConnection(signal) {
      const body = await postJson<{ probe: UserOSSTestResult }>(
        '/assets/settings/oss/test',
        {},
        signal,
      )
      return body.probe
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
    resolve: (resourceId, mode, signal) => run(() => adapter.resolve(resourceId, mode, signal)),
    resolveDescriptor: (token, signal) => run(() => adapter.resolveDescriptor(token, signal)),
    remove: (resourceId, signal) => run(() => adapter.remove(resourceId, signal)),
    releaseUpload: (uploadKey, signal) => run(() => adapter.releaseUpload(uploadKey, signal)),
    listOwnResources: (filter, signal) => run(() => adapter.listOwnResources(filter, signal)),
    listTrash: (filter, signal) => run(() => adapter.listTrash(filter, signal)),
    trash: (resourceIds, signal) => run(() => adapter.trash(resourceIds, signal)),
    restore: (resourceIds, signal) => run(() => adapter.restore(resourceIds, signal)),
    purge: (resourceIds, signal) => run(() => adapter.purge(resourceIds, signal)),
    listFolders: (filter, signal) => run(() => adapter.listFolders(filter, signal)),
    bindScope: (resourceId, scope, signal) => run(() => adapter.bindScope(resourceId, scope, signal)),
    unbindScope: (resourceId, scope, signal) =>
      run(() => adapter.unbindScope(resourceId, scope, signal)),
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
    listOffloadJobs: (filter, signal) => run(() => adapter.listOffloadJobs(filter, signal)),
    listDeletionJobs: (filter, signal) => run(() => adapter.listDeletionJobs(filter, signal)),
    getPolicy: (signal) => run(() => adapter.getPolicy(signal)),
    savePolicy: (draft, expectedRevision, signal) =>
      run(() => adapter.savePolicy(draft, expectedRevision, signal)),
    resetPolicy: (expectedRevision, signal) =>
      run(() => adapter.resetPolicy(expectedRevision, signal)),
    getSettings: (signal) => run(() => adapter.getSettings(signal)),
    saveSettings: (req, signal) => run(() => adapter.saveSettings(req, signal)),
    testConnection: (signal) => run(() => adapter.testConnection(signal)),
  }
}

/**
 * logicalmodel 能力包 HTTP 适配器（公共目录读轴 + 后台模型投影读轴 + 分组读轴）。
 *
 * 职责边界：
 * - 调后端公共 `/api/models`、`/api/models/{code}` 与后台 `/admin/logical-models`、
 *   `/admin/user-groups` 端点做 wire DTO ↔ 端口类型翻译；
 * - 不判权限、不改目录归属、不复制 revision / 分组系数规则；
 * - 会话 Cookie 由 HttpOnly 头维持，所有请求 `credentials: 'include'`；
 * - AbortSignal 原样透传给注入的 fetch 实现，取消语义保留。
 */

import { HttpError, joinUrl, requestJson, type FetchLike } from '@/foundation/http'
import { MODEL_DEFAULT_SCOPE } from './contracts'
import type {
  AdminModelDTO,
  AdminLogicalModelDetailDTO,
  LogicalModelError,
  LogicalModelErrorCode,
  LogicalModelDTO,
  LogicalModelDetailDTO,
  LogicalModelPriceSKUDTO,
  LogicalModelRevisionDTO,
  LogicalModelRouteDTO,
  LogicalModelWriteInput,
  FrontendModelDetailWire,
  FrontendModelSummaryDTO,
  LogicalModelSimulationIntentDTO,
  LogicalModelSimulationResultDTO,
  LogicalPriceSKUWriteInput,
  LogicalRevisionPublishInput,
  LogicalRouteWriteInput,
  ModelDefaultResolveWire,
  ModelDefaultRowWire,
  ModelDefaultSettingView,
  ModelDefaultView,
  UserGroup,
  UserGroupWire,
  UserGroupWriteInput,
} from './contracts'
import type {
  GroupDirectoryAdminPort,
  LogicalModelAdminDetailPort,
  LogicalModelAdminPort,
  LogicalModelAdminWritePort,
  LogicalModelCatalogPort,
  LogicalModelDefaultsAdminPort,
  LogicalModelDefaultsPort,
  LogicalModelSimulationPort,
} from './ports'

/** 适配器装配依赖：baseUrl 由 app 注入，fetch 实现可伪造。 */
export interface LogicalModelAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

/** 适配器聚合公共目录读轴、后台读/写轴、后台详情轴、默认模型轴与分组目录轴；app 可按需取其中任一轴注入。 */
export interface LogicalModelAdapter
  extends LogicalModelAdminPort,
    LogicalModelAdminWritePort,
    LogicalModelAdminDetailPort,
    LogicalModelSimulationPort,
    LogicalModelCatalogPort,
    LogicalModelDefaultsPort,
    LogicalModelDefaultsAdminPort,
    GroupDirectoryAdminPort {}

/** wire code + HTTP status → 分类 kind；未知归 unknown，原始 code 保留。 */
function classify(code: string, status: number, message: string): LogicalModelError {
  let kind: LogicalModelErrorCode
  switch (code) {
    case 'logicalmodel.forbidden':
      kind = 'forbidden'
      break
    case 'logicalmodel.not_found':
      kind = 'route'
      break
    case 'logicalmodel.method':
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
        case 409:
          kind = 'conflict'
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

function isLogicalModelError(err: unknown): err is LogicalModelError {
  return (
    typeof err === 'object' &&
    err !== null &&
    typeof (err as LogicalModelError).kind === 'string' &&
    typeof (err as LogicalModelError).status === 'number' &&
    typeof (err as LogicalModelError).code === 'string'
  )
}

function normalize(err: unknown): LogicalModelError {
  if (isLogicalModelError(err)) return err
  if (err instanceof HttpError) {
    return classify(err.code ?? '', err.status, err.message)
  }
  if (err instanceof Error && err.name === 'AbortError') {
    return { kind: 'aborted', status: 0, code: '', message: err.message }
  }
  const message = err instanceof Error ? err.message : String(err)
  return { kind: 'network', status: 0, code: '', message }
}

/**
 * 公共目录 URL：后端公共路由自身已挂 `/api/models`，而装配层 baseUrl 默认为 `/api`
 * （部署层把 `/api/*` 根路径映射到后端；后台轴靠它拼出 `/api/admin/*`）。
 * 对公共轴若直接拼会得到不存在的 `/api/api/models`，故 base 以 `/api` 结尾时去掉该前缀再拼。
 */
function catalogUrl(baseUrl: string, path: string): string {
  const base = baseUrl.replace(/\/$/, '')
  if (base.endsWith('/api')) return `${base.slice(0, -4)}${path}`
  return joinUrl(baseUrl, path)
}

/** 写表单 → wire snake_case 载荷；时间戳与四事实（默认 / 覆盖数 / 用户数 / 渠道）由后端投影，前端不下发。 */
function toWire(input: UserGroupWriteInput): Omit<UserGroupWire, 'channel_ids' | 'is_default' | 'override_count' | 'user_count'> {
  return {
    id: '',
    code: input.code.trim(),
    name: input.name.trim(),
    description: input.description.trim(),
    badge_label: input.badgeLabel.trim(),
    badge_style: input.badgeStyle.trim(),
    sort_order: input.sortOrder,
    ratio_basis_points: input.ratioBasisPoints,
    points_per_usd: input.pointsPerUsd,
    points_per_cny: input.pointsPerCny,
    all_channels: input.allChannels,
    model_overrides: input.modelOverrides ?? [],
    created_at: '',
    updated_at: '',
  }
}

function fromWire(wire: UserGroupWire): UserGroup {
  return {
    id: wire.id,
    code: wire.code,
    name: wire.name,
    description: wire.description ?? '',
    badgeLabel: wire.badge_label ?? '',
    badgeStyle: wire.badge_style ?? '',
    sortOrder: wire.sort_order ?? 0,
    ratioBasisPoints: wire.ratio_basis_points ?? 0,
    pointsPerUsd: wire.points_per_usd ?? 0,
    pointsPerCny: wire.points_per_cny ?? 0,
    allChannels: wire.all_channels,
    modelOverrides: wire.model_overrides ?? [],
    channelIds: wire.channel_ids ?? [],
    isDefault: wire.is_default,
    overrideCount: wire.override_count ?? 0,
    userCount: wire.user_count ?? 0,
    createdAt: wire.created_at,
    updatedAt: wire.updated_at,
  }
}

/**
 * 模型写表单 → wire snake_case 载荷。只下发后端接受的描述字段；
 * 价格字段新增模型后端有默认值，但 input 不含价格，这里补 0 保证 wire 完整且通过非负校验。
 * id / revision 指针 / 时间戳均由后端生成，不下发。
 */
function toModelWire(input: LogicalModelWriteInput) {
  return {
    code: input.code.trim(),
    name: input.name.trim(),
    icon: input.icon.trim(),
    description: input.description.trim(),
    capability: input.capability.trim(),
    enabled: input.enabled,
    sort_order: input.sortOrder,
    price_policy: input.pricePolicy.trim(),
    billing_mode: input.billingMode.trim(),
    unit_price_microcredits: input.unitPriceMicrocredits ?? 0,
    input_token_price_microcredits: input.inputTokenPriceMicrocredits ?? 0,
    output_token_price_microcredits: input.outputTokenPriceMicrocredits ?? 0,
    cached_token_price_microcredits: input.cachedTokenPriceMicrocredits ?? 0,
    cache_write_token_price_microcredits: input.cacheWriteTokenPriceMicrocredits ?? 0,
  }
}

/** 路由写表单 → wire；`id` 有值才下发（新建时后端忽略）。 */
function toRouteWire(input: LogicalRouteWriteInput): Record<string, unknown> {
  const wire: Record<string, unknown> = {
    logical_model_revision_id: input.logicalModelRevisionId,
    channel_model_id: input.channelModelId,
    enabled: input.enabled,
    priority: input.priority,
    weight: input.weight,
  }
  if (input.id) wire.id = input.id
  return wire
}

/** 价格 SKU 写表单 → wire snake_case；`id` 有值才下发（新建时后端忽略），version 由后端生成。 */
function toPriceSKUWire(input: LogicalPriceSKUWriteInput): Record<string, unknown> {
  const wire: Record<string, unknown> = {
    logical_model_revision_id: input.logicalModelRevisionId,
    code: input.code.trim(),
    name: input.name.trim(),
    selector_key: input.selectorKey.trim(),
    selector: input.selector ?? {},
    billing_mode: input.billingMode.trim(),
    unit_price_microcredits: input.unitPriceMicrocredits,
    input_token_price_microcredits: input.inputTokenPriceMicrocredits,
    output_token_price_microcredits: input.outputTokenPriceMicrocredits,
    cached_token_price_microcredits: input.cachedTokenPriceMicrocredits,
    priority: input.priority,
    enabled: input.enabled,
  }
  if (input.id) wire.id = input.id
  return wire
}

/** 系统默认行 wire（`defaultRowDTO`）→ 端口投影；scope / scope_id 原样保留，不做作用域判定。 */
function fromDefaultRow(wire: ModelDefaultRowWire): ModelDefaultSettingView {
  return {
    modelId: wire.model_id,
    scope: wire.scope,
    scopeId: wire.scope_id,
    capability: wire.capability,
    revision: wire.revision,
  }
}

export function createLogicalModelAdapter(deps: LogicalModelAdapterDeps): LogicalModelAdapter {
  const fetchImpl = deps.fetchImpl
  const baseUrl = deps.baseUrl ?? ''
  /**
   * 会话内 CAS 续写水位：GET /api/model-defaults 当前不下发 revision，
   * 成功写回后把响应里的新 revision 记在这里，下一次 getDefault 带出，
   * 避免连续写都用 0 触发 409。后端在 GET 补 revision 后以 wire 值为准。
   */
  const revisionByCapability = new Map<string, number>()

  return {
    async listModels(signal) {
      return requestJson<AdminModelDTO[]>(
        joinUrl(baseUrl, '/admin/logical-models'),
        { method: 'GET', credentials: 'include', signal },
        fetchImpl,
      )
    },
    async createModel(input, signal) {
      try {
        return await requestJson<LogicalModelDTO>(
          joinUrl(baseUrl, '/admin/logical-models'),
          {
            method: 'POST',
            credentials: 'include',
            signal,
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(toModelWire(input)),
          },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },
    async updateModel(id, input, signal) {
      try {
        return await requestJson<LogicalModelDTO>(
          joinUrl(baseUrl, `/admin/logical-models/${encodeURIComponent(id)}`),
          {
            method: 'PUT',
            credentials: 'include',
            signal,
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(toModelWire(input)),
          },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },
    async archiveModel(id, signal) {
      try {
        await requestJson<Record<string, never>>(
          joinUrl(baseUrl, `/admin/logical-models/${encodeURIComponent(id)}`),
          { method: 'DELETE', credentials: 'include', signal },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },
    async publishRevision(modelId, input, signal) {
      try {
        return await requestJson<LogicalModelRevisionDTO>(
          joinUrl(baseUrl, `/admin/logical-models/${encodeURIComponent(modelId)}/revisions`),
          {
            method: 'POST',
            credentials: 'include',
            signal,
            headers: { 'Content-Type': 'application/json' },
            // capability_spec / default_options 为 JSON 对象，直接随请求体提交；
            // 空对象归一由后端发布路径处理。
            body: JSON.stringify({
              capability_spec: input.capabilitySpec,
              default_options: input.defaultOptions,
            }),
          },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },
    async saveRoute(input, signal) {
      try {
        return await requestJson<LogicalModelRouteDTO>(
          joinUrl(baseUrl, '/admin/logical-routes'),
          {
            method: 'POST',
            credentials: 'include',
            signal,
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(toRouteWire(input)),
          },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },
    async deleteRoute(id, signal) {
      try {
        await requestJson<Record<string, never>>(
          joinUrl(baseUrl, `/admin/logical-routes/${encodeURIComponent(id)}`),
          { method: 'DELETE', credentials: 'include', signal },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },
    async savePriceSKU(input, signal) {
      try {
        return await requestJson<LogicalModelPriceSKUDTO>(
          joinUrl(baseUrl, '/admin/logical-price-skus'),
          {
            method: 'POST',
            credentials: 'include',
            signal,
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(toPriceSKUWire(input)),
          },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },
    async deletePriceSKU(id, signal) {
      try {
        await requestJson<Record<string, never>>(
          joinUrl(baseUrl, `/admin/logical-price-skus/${encodeURIComponent(id)}`),
          { method: 'DELETE', credentials: 'include', signal },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },
    async getAdminModelDetail(id, signal) {
      try {
        const wire = await requestJson<AdminLogicalModelDetailDTO>(
          joinUrl(baseUrl, `/admin/logical-models/${encodeURIComponent(id)}/detail`),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
        return {
          model: wire.model,
          revision: wire.revision,
          routes: wire.routes ?? [],
          price_skus: wire.price_skus ?? [],
          route_available: wire.route_available,
          route_error: wire.route_error,
          capability_source_error: wire.capability_source_error,
        }
      } catch (err) {
        throw normalize(err)
      }
    },
    async simulateModel(modelId, intent, signal) {
      try {
        return await requestJson<LogicalModelSimulationResultDTO>(
          joinUrl(baseUrl, `/admin/logical-models/${encodeURIComponent(modelId)}/simulate`),
          {
            method: 'POST',
            credentials: 'include',
            signal,
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(intent satisfies LogicalModelSimulationIntentDTO),
          },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },
    async listCatalog(signal) {
      try {
        const models = await requestJson<FrontendModelSummaryDTO[] | null>(
          catalogUrl(baseUrl, '/api/models'),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
        return models ?? []
      } catch (err) {
        throw normalize(err)
      }
    },
    async getCatalogModel(code, signal) {
      const normalized = code.trim()
      if (normalized === '') {
        throw {
          kind: 'invalid',
          status: 0,
          code: '',
          message: 'model code is required',
        } satisfies LogicalModelError
      }
      try {
        const wire = await requestJson<FrontendModelDetailWire>(
          catalogUrl(baseUrl, `/api/models/${encodeURIComponent(normalized)}`),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
        // 公共 wire 仅含 model / revision? / routes?；price_skus 公共端点不下发，投影预留空集。
        return {
          model: wire.model,
          revision: wire.revision,
          routes: wire.routes ?? [],
          price_skus: [],
        }
      } catch (err) {
        throw normalize(err)
      }
    },
    async getDefault(capability, signal) {
      const normalized = capability.trim()
      if (normalized === '') {
        throw {
          kind: 'invalid',
          status: 0,
          code: '',
          message: 'capability is required',
        } satisfies LogicalModelError
      }
      try {
        const wire = await requestJson<ModelDefaultResolveWire>(
          catalogUrl(baseUrl, `/api/model-defaults?capability=${encodeURIComponent(normalized)}`),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
        const found = wire?.found === true
        return {
          modelId: found ? wire.model_id ?? '' : '',
          scope: found ? wire.scope ?? '' : '',
          found,
          revision: wire?.revision ?? (found ? revisionByCapability.get(normalized) ?? 0 : 0),
        } satisfies ModelDefaultView
      } catch (err) {
        throw normalize(err)
      }
    },
    async setDefault(capability, modelId, expectedRevision, signal) {
      const normalizedCapability = capability.trim()
      const normalizedModelId = modelId.trim()
      if (normalizedCapability === '' || normalizedModelId === '') {
        throw {
          kind: 'invalid',
          status: 0,
          code: '',
          message: 'capability and model_id are required',
        } satisfies LogicalModelError
      }
      try {
        const wire = await requestJson<ModelDefaultRowWire>(
          catalogUrl(baseUrl, '/api/model-defaults'),
          {
            method: 'PUT',
            credentials: 'include',
            signal,
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({
              capability: normalizedCapability,
              model_id: normalizedModelId,
              expected_revision: expectedRevision,
            }),
          },
          fetchImpl,
        )
        const view: ModelDefaultView = {
          modelId: wire.model_id,
          scope: wire.scope,
          found: true,
          revision: wire.revision,
        }
        revisionByCapability.set(normalizedCapability, wire.revision)
        return view
      } catch (err) {
        throw normalize(err)
      }
    },
    async listSystemDefaults(signal) {
      try {
        const wire = await requestJson<ModelDefaultRowWire[] | null>(
          joinUrl(baseUrl, '/admin/model-defaults?scope=' + MODEL_DEFAULT_SCOPE.system),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
        return (wire ?? []).map(fromDefaultRow)
      } catch (err) {
        throw normalize(err)
      }
    },
    async setSystemDefault(capability, modelId, expectedRevision, signal) {
      const normalizedCapability = capability.trim()
      const normalizedModelId = modelId.trim()
      if (normalizedCapability === '' || normalizedModelId === '') {
        throw {
          kind: 'invalid',
          status: 0,
          code: '',
          message: 'capability and model_id are required',
        } satisfies LogicalModelError
      }
      try {
        const wire = await requestJson<ModelDefaultRowWire>(
          joinUrl(baseUrl, '/admin/model-defaults'),
          {
            method: 'PUT',
            credentials: 'include',
            signal,
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({
              // system 行的 scope_id 由后端归一为空串；这里显式下发，避免依赖缺省值。
              scope: MODEL_DEFAULT_SCOPE.system,
              scope_id: '',
              capability: normalizedCapability,
              model_id: normalizedModelId,
              expected_revision: expectedRevision,
            }),
          },
          fetchImpl,
        )
        return fromDefaultRow(wire)
      } catch (err) {
        throw normalize(err)
      }
    },
    async listGroups(signal) {
      try {
        const wire = await requestJson<UserGroupWire[]>(
          joinUrl(baseUrl, '/admin/user-groups'),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
        return (wire ?? []).map(fromWire)
      } catch (err) {
        throw normalize(err)
      }
    },
    async createGroup(input, signal) {
      try {
        const wire = await requestJson<UserGroupWire>(
          joinUrl(baseUrl, '/admin/user-groups'),
          {
            method: 'POST',
            credentials: 'include',
            signal,
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(toWire(input)),
          },
          fetchImpl,
        )
        return fromWire(wire)
      } catch (err) {
        throw normalize(err)
      }
    },
    async updateGroup(id, input, signal) {
      try {
        const wire = await requestJson<UserGroupWire>(
          joinUrl(baseUrl, `/admin/user-groups/${id}`),
          {
            method: 'PUT',
            credentials: 'include',
            signal,
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(toWire(input)),
          },
          fetchImpl,
        )
        return fromWire(wire)
      } catch (err) {
        throw normalize(err)
      }
    },
    async deleteGroup(id, signal) {
      try {
        await requestJson<Record<string, never>>(
          joinUrl(baseUrl, `/admin/user-groups/${id}`),
          { method: 'DELETE', credentials: 'include', signal },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },
    async listGroupChannels(groupId, signal) {
      try {
        const wire = await requestJson<{ channel_ids?: string[] | null }>(
          joinUrl(baseUrl, `/admin/user-groups/${encodeURIComponent(groupId)}/channels`),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
        return Array.isArray(wire?.channel_ids) ? wire.channel_ids : []
      } catch (err) {
        throw normalize(err)
      }
    },
    async replaceGroupChannels(groupId, channelIds, signal) {
      try {
        await requestJson<Record<string, never>>(
          joinUrl(baseUrl, `/admin/user-groups/${encodeURIComponent(groupId)}/channels`),
          {
            method: 'PUT',
            credentials: 'include',
            signal,
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ channel_ids: channelIds }),
          },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },
  }
}

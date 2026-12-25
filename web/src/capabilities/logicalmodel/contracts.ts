/**
 * logicalmodel 能力包 wire 合同（公共模型目录 + 后台模型投影 + 用户分组读轴）。
 *
 * 只声明线上 JSON 形状，不含目录归属规则；适配器负责 DTO ↔ 端口类型翻译。
 * 字段名对齐后端 Go json tag，后端补 tag / 改名时需同步本文件。
 */

/**
 * 公共模型目录行（`GET /api/models`，后端 `api.LogicalModel`）。
 * 与后台投影 `AdminModelDTO` 不同：公共行带图标/描述/排序、价格字段与 revision 指针；
 * 匿名与普通用户可读，不经过 `/admin/*` 管理员门禁。
 */
export interface LogicalModelDTO {
  id: string
  code: string
  name: string
  icon?: string
  description?: string
  capability: string
  enabled: boolean
  sort_order: number
  revision_sequence: number
  active_revision_id: string
  source_channel_model_id?: string
  price_policy?: string
  billing_mode?: string
  unit_price_microcredits: number
  input_token_price_microcredits: number
  output_token_price_microcredits: number
  cached_token_price_microcredits: number
  cache_write_token_price_microcredits: number
  legacy_model_ids?: string[]
  archived_at?: string
  created_at: string
  updated_at: string
}

/**
 * 公共模型目录摘要行（`GET /api/models`）。
 * 仅承载目录候选所需字段：不下发价格、revision 指针、图标 / 描述与启停态；
 * 合格集隐含启用，消费方不再按 `enabled` 过滤。
 */
export interface FrontendModelSummaryDTO {
  id: string
  code: string
  name: string
  capability: string
  sort_order: number
}

/** 公共模型详情内嵌的 revision（`GET /api/models/{code}` → `revision`）。 */
export interface LogicalModelRevisionDTO {
  id: string
  logical_model_id: string
  version: number
  capability_spec: unknown
  default_options: unknown
  created_by: string
  created_at: string
}

/** 公共模型详情内嵌的路由行（`GET /api/models/{code}` → `routes`）。 */
export interface LogicalModelRouteDTO {
  id: string
  logical_model_revision_id: string
  channel_model_id: string
  enabled: boolean
  priority: number
  weight: number
  created_at: string
  updated_at: string
}

/**
 * 后台详情 / 目录投影里的单条线路可用性事实（后端 `api.AdminRouteView`）。
 * 与公共路由 `LogicalModelRouteDTO` 不同：不带 revision id / 时间戳，
 * 携带渠道与渠道模型启用态、能力冲突与原因。
 */
export interface AdminLogicalModelRouteDTO {
  route_id: string
  channel_model_id: string
  channel_id: string
  enabled: boolean
  priority: number
  weight: number
  channel_enabled: boolean
  channel_model_enabled: boolean
  capability_conflict: boolean
  reason?: string
}

/**
 * 后台模型详情投影（`GET /admin/logical-models/{id}/detail`）。
 * 可用性事实（route_available / route_error / capability_source_error / routes）
 * 由后端 simulation.Project 同一遍投影给出；适配器只做数组归一与原样透传。
 */
export interface AdminLogicalModelDetailDTO {
  model: LogicalModelDTO
  revision?: LogicalModelRevisionDTO
  price_skus: LogicalModelPriceSKUDTO[]
  route_available: boolean
  route_error?: string
  capability_source_error?: string
  routes: AdminLogicalModelRouteDTO[]
}

/** 后台价格 SKU wire（后端 `api.PriceSKU`，price_skus 行）。 */
export interface LogicalModelPriceSKUDTO {
  id: string
  logical_model_revision_id: string
  code: string
  name: string
  selector_key: string
  selector: unknown
  billing_mode: string
  unit_price_microcredits: number
  input_token_price_microcredits: number
  output_token_price_microcredits: number
  cached_token_price_microcredits: number
  priority: number
  enabled: boolean
  version: number
  created_at: string
  updated_at: string
}

/**
 * 模型详情：公共详情（`GET /api/models/{code}`）专用。
 *
 * - 公共详情：后端仅在有 active revision 且 revision / routes 可读时附带 `revision` / `routes`；
 *   公共端点不下发 `price_skus`，消费方按空数组处理。
 * - 后台详情（`GET /admin/logical-models/{id}/detail`）见 `AdminLogicalModelDetailDTO`，
 *   线路形状与可用性投影字段与公共详情不同，二者不混用。
 */
export interface LogicalModelDetailDTO {
  model: LogicalModelDTO
  revision?: LogicalModelRevisionDTO
  routes: LogicalModelRouteDTO[]
  price_skus: LogicalModelPriceSKUDTO[]
}

/**
 * 后台模型投影行（`GET /admin/logical-models`），不含归档行。
 * active revision 的原始 capability spec 随本行透传（`capability_spec`）；
 * 无 active revision 时后端省略该键。适配器只做原样透传，不解析 spec、
 * 不逐行二次读详情、不做会话内 spec 缓存或降级。
 */
export interface AdminModelDTO {
  id: string
  code: string
  name: string
  icon?: string
  description?: string
  capability: string
  enabled: boolean
  sort_order: number
  revision_sequence: number
  active_revision_id?: string
  source_channel_model_id?: string
  price_policy?: string
  billing_mode?: string
  unit_price_microcredits: number
  capability_spec?: unknown
  route_available: boolean
  route_error?: string
  capability_source_error?: string
  routes?: AdminLogicalModelRouteDTO[]
  updated_at: string
}

/** 模型写输入（admin camelCase；适配器翻译成 wire snake_case）。 */
export interface LogicalModelWriteInput {
  code: string
  name: string
  icon: string
  description: string
  capability: string
  enabled: boolean
  sortOrder: number
  pricePolicy: string
  billingMode: string
  unitPriceMicrocredits?: number
  inputTokenPriceMicrocredits?: number
  outputTokenPriceMicrocredits?: number
  cachedTokenPriceMicrocredits?: number
  cacheWriteTokenPriceMicrocredits?: number
}

/** 线路模拟意图：后端只接受 capability / operation / input，不接受 options。 */
export interface LogicalModelSimulationIntentDTO {
  capability: string
  operation: string
  input?: Record<string, number>
}

export interface LogicalModelSimulationCandidateDTO {
  route_id: string
  channel_model_id: string
  channel_id: string
  enabled: boolean
  priority: number
  weight: number
  channel_enabled: boolean
  channel_model_enabled: boolean
  capability_config?: unknown
  capability_spec?: unknown
  in_pool: boolean
  matched: boolean
  selected: boolean
  reasons?: string[]
}

/** `POST /admin/logical-models/{id}/simulate` 只读诊断结果。 */
export interface LogicalModelSimulationResultDTO {
  model_id: string
  capability: string
  operation: string
  product_match: boolean
  product_match_reasons?: string[]
  selected_route_id?: string
  candidates: LogicalModelSimulationCandidateDTO[]
  error_category?: string
}

/** 发布修订写输入（capability_spec / default_options 为 JSON 对象；缺省由后端归一 `{}`）。 */
export interface LogicalRevisionPublishInput {
  capabilitySpec: unknown
  defaultOptions: unknown
}

/** 路由写输入（admin camelCase；`id` 有值才下发，新建时后端忽略）。 */
export interface LogicalRouteWriteInput {
  id?: string
  logicalModelRevisionId: string
  channelModelId: string
  enabled: boolean
  priority: number
  weight: number
}

/** 价格 SKU 写输入（admin camelCase；`id` 有值才下发，新建时后端忽略）。 */
export interface LogicalPriceSKUWriteInput {
  id?: string
  logicalModelRevisionId: string
  code: string
  name: string
  selectorKey: string
  selector: unknown
  billingMode: string
  unitPriceMicrocredits: number
  inputTokenPriceMicrocredits: number
  outputTokenPriceMicrocredits: number
  cachedTokenPriceMicrocredits: number
  priority: number
  enabled: boolean
}

/** 单模型倍率覆盖 wire（后端 `api.GroupOverride`，snake_case 键）。 */
export interface GroupOverrideWire {
  model_key: string
  ratio_basis_points?: number
  points_per_usd_microcredits?: number
  points_per_cny_microcredits?: number
}

/** 一个用户分组 wire（后端 `UserGroup`）。 */
export interface UserGroupWire {
  id: string
  code: string
  name: string
  description?: string
  badge_label?: string
  badge_style?: string
  sort_order: number
  ratio_basis_points: number
  points_per_usd: number
  points_per_cny: number
  all_channels: boolean
  model_overrides: GroupOverrideWire[]
  created_at: string
  updated_at: string
}

/** 新建 / 编辑用户分组的写表单（admin 域 camelCase；适配器翻译成 wire snake_case）。 */
export interface UserGroupWriteInput {
  code: string
  name: string
  description: string
  badgeLabel: string
  badgeStyle: string
  sortOrder: number
  ratioBasisPoints: number
  pointsPerUsd: number
  pointsPerCny: number
  allChannels: boolean
  /** 单模型倍率覆盖；空数组等价 `[]`，后端不写 null。 */
  modelOverrides: GroupOverrideWire[]
}

/** 一个用户分组在前端的投影。 */
export interface UserGroup {
  id: string
  code: string
  name: string
  description: string
  badgeLabel: string
  badgeStyle: string
  sortOrder: number
  ratioBasisPoints: number
  pointsPerUsd: number
  pointsPerCny: number
  allChannels: boolean
  modelOverrides: GroupOverrideWire[]
  createdAt: string
  updatedAt: string
}

/**
 * `GET /api/model-defaults` 的解析结果 wire：未设置时 found=false 且 model_id 为空串。
 * 后端当前不下发 revision；若后续补字段则优先采用该字段，
 * 否则由适配器用写回响应的 revision 做会话内续写（见 adapter.getDefault）。
 */
export interface ModelDefaultResolveWire {
  model_id: string
  scope: string
  found: boolean
  revision?: number
}

/** 写回 / 管理端点返回的存储行 wire（`defaultRowDTO`）。 */
export interface ModelDefaultRowWire {
  model_id: string
  scope: string
  scope_id: string
  capability: string
  revision: number
}

/** 模型默认端口投影：revision 供下一次 CAS 写回；未设置时为 0。 */
export interface ModelDefaultView {
  modelId: string
  scope: string
  found: boolean
  revision: number
}

/**
 * 系统级默认模型行投影（`GET/PUT /admin/model-defaults` 的 `defaultRowDTO`）。
 * scope 恒为 `system`、scope_id 为空串；`revision` 是该行的 CAS 水位。
 */
export interface ModelDefaultSettingView {
  modelId: string
  scope: string
  scopeId: string
  capability: string
  revision: number
}

/** 后端 wire scope 值（对齐 api.ScopeSystem / api.ScopeUser），不是前端字段清单。 */
export const MODEL_DEFAULT_SCOPE = {
  system: 'system',
  user: 'user',
} as const

export type LogicalModelErrorCode =
  | 'invalid'
  | 'unauthenticated'
  | 'forbidden'
  | 'route'
  | 'method'
  | 'conflict'
  | 'unavailable'
  | 'aborted'
  | 'network'
  | 'unknown'

/** 能力包分类化失败：保留 HTTP 状态与后端原始 code，不解析 message 做分支。 */
export interface LogicalModelError {
  kind: LogicalModelErrorCode
  status: number
  /** 后端原始 wire code；网络失败时为空串。 */
  code: string
  message: string
}

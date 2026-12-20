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
  input_price_microcredits: number
  output_price_microcredits: number
  cached_price_microcredits: number
  cache_write_price_microcredits: number
  legacy_model_ids_json?: string
  archived_at?: string
  created_at: string
  updated_at: string
}

/** 公共模型详情内嵌的 revision（`GET /api/models/{code}` → `revision`）。 */
export interface LogicalModelRevisionDTO {
  id: string
  logical_model_id: string
  version: number
  capability_spec_json: string
  default_options_json: string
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
 * 公共模型详情（`GET /api/models/{code}`）。
 * 后端仅在模型有 active revision 且 revision / routes 可读时附带 `revision` / `routes`。
 */
export interface LogicalModelDetailDTO {
  model: LogicalModelDTO
  revision?: LogicalModelRevisionDTO
  routes?: LogicalModelRouteDTO[]
}

/** 后台模型投影行（`GET /admin/logical-models`），不含归档行与原始 revision 载荷。 */
export interface AdminModelDTO {
  id: string
  code: string
  name: string
  capability: string
  enabled: boolean
  revision_sequence: number
  active_revision_id?: string
  source_channel_model_id?: string
  price_policy?: string
  billing_mode?: string
  updated_at: string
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
  model_overrides_json?: string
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
  /** 单模型倍率覆盖 JSON；后端按原样持久化，空串等价 `[]`。 */
  modelOverridesJson: string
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
  modelOverridesJson: string
  createdAt: string
  updatedAt: string
}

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

/**
 * logicalmodel 能力包对外合同（对齐 `backend/capability/logicalmodel/surface/http`）。
 *
 * - 公开读：`/api/models`、`/api/models/{code}`；
 * - 管理写：`/admin/logical-models`、`/admin/logical-routes`、`/admin/logical-price-skus`、`/admin/user-groups`；
 * - 后端无 `{ data }` 信封，直接返回结构体或数组；无管理端 GET 列表端点。
 */

export interface LogicalModel {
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

export interface LogicalModelRevision {
  id: string
  logical_model_id: string
  version: number
  capability_spec_json: string
  default_options_json: string
  created_by: string
  created_at: string
}

export interface LogicalModelRoute {
  id: string
  logical_model_revision_id: string
  channel_model_id: string
  enabled: boolean
  priority: number
  weight: number
  created_at: string
  updated_at: string
}

export interface LogicalModelDetail {
  model: LogicalModel
  revision?: LogicalModelRevision
  routes?: LogicalModelRoute[]
}

export interface LogicalModelPriceSKU {
  id: string
  logical_model_revision_id: string
  code: string
  name: string
  selector_key: string
  selector_json: string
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

export interface UserGroup {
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

export interface CreateRevisionRequest {
  capability_spec_json?: unknown
  default_options_json?: unknown
}

export type LogicalModelErrorCode =
  | 'not_found'
  | 'forbidden'
  | 'invalid'
  | 'aborted'
  | 'network'
  | 'unknown'

export interface LogicalModelError {
  kind: LogicalModelErrorCode
  status: number
  code: string
  message: string
}

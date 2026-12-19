/**
 * channeladmin 能力包对外合同（对齐 `backend/capability/channeladmin/surface/http`）。
 *
 * - 全部挂在根路径 `/admin/channels`、`/admin/channel-models`、`/admin/price-tiers`；
 * - 后端无 channel-models / price-tiers / 单渠道 GET 端点。
 */

export interface Channel {
  id: string
  user_id?: string
  scope: string
  enabled: boolean
  name: string
  sort_order: number
  base_url: string
  api_format: string
  concurrency_limit: number
  proxy_url?: string
  models_json?: string
  retired_models_json?: string
  catalog_provider_id?: string
  created_at: string
  updated_at: string
}

export interface ChannelWrite {
  id?: string
  user_id?: string
  scope?: string
  enabled: boolean
  name: string
  sort_order: number
  base_url: string
  api_key?: string
  secret_key?: string
  api_format?: string
  concurrency_limit: number
  proxy_url?: string
  models_json?: string
  retired_models_json?: string
  headers_json?: string
  catalog_provider_id?: string
}

export interface ChannelModel {
  id: string
  channel_id: string
  model_key: string
  provider_model_key: string
  display_name: string
  channel_label: string
  tags_json?: string
  description?: string
  sort_order: number
  icon?: string
  capability: string
  protocol: string
  billing_mode: string
  unit_price_microcredits: number
  input_token_price_microcredits: number
  output_token_price_microcredits: number
  cached_token_price_microcredits: number
  cache_write_token_price_microcredits: number
  price_configured: boolean
  enabled: boolean
  price_version: number
  price_currency: string
  capability_config_json?: string
  capability_version: number
  catalog_model_key?: string
  reference_video_billing?: string
  created_at: string
  updated_at: string
}

export interface PriceTier {
  id: string
  channel_model_id: string
  selector_key: string
  selector_json: string
  resolution?: string
  video_seconds?: number
  provider_model_key?: string
  billing_mode?: string
  unit_price_microcredits: number
  input_token_price_microcredits: number
  output_token_price_microcredits: number
  cached_token_price_microcredits: number
  cache_write_token_price_microcredits: number
  token_price_rules_enabled: boolean
  token_price_rules_json?: string
  reference_video_unit_price_microcredits: number
  reference_video_output_token_price_microcredits: number
  price_configured: boolean
  enabled: boolean
  price_version: number
  created_at: string
  updated_at: string
}

export type ChannelAdminErrorCode =
  | 'forbidden'
  | 'not_found'
  | 'method'
  | 'invalid'
  | 'aborted'
  | 'network'
  | 'unknown'

export interface ChannelAdminError {
  kind: ChannelAdminErrorCode
  status: number
  code: string
  message: string
}

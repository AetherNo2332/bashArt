/**
 * channeladmin 能力包 wire 合同（后端 DTO 形状镜像）。
 *
 * 这里只声明线上 JSON 形状，不含业务规则；适配器负责 DTO ↔ 端口类型翻译。
 * 字段名对齐后端 Go json tag，后端补 tag / 改名时需同步本文件。
 *
 * 安全口径：日志只持久化元数据与脱敏后的错误摘要，前端不接收、不展示请求 / 响应报文。
 */

// ---------------------------------------------------------------------------
// 渠道 / 模型 / 健康 / 上游候选
// ---------------------------------------------------------------------------

/** 后台渠道行（`GET /admin/channels`），不含凭证字段。 */
export interface AdminChannelDTO {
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
  revision: number
  created_at: string
  updated_at: string
}

/** 跨渠道模型聚合行（`GET /admin/channel-models/snapshot`）。 */
export interface AdminChannelModelDTO {
  channel_id: string
  channel_name: string
  channel_enabled: boolean
  channel_model_id: string
  model_key: string
  provider_model_key?: string
  display_name: string
  channel_label?: string
  tags_json?: string
  description?: string
  icon?: string
  capability: string
  protocol: string
  billing_mode?: string
  unit_price_microcredits: number
  input_token_price_microcredits: number
  output_token_price_microcredits: number
  cached_token_price_microcredits: number
  cache_write_token_price_microcredits: number
  price_configured: boolean
  capability_config_json?: string
  price_version?: number
  price_currency?: string
  catalog_model_key?: string
  reference_video_billing?: string
  capability_version?: number
  enabled: boolean
  sort_order: number
  revision: number
  updated_at: string
}

/** 声明式规格价格档（`GET /admin/price-tiers?channel_model_id=...`）。 */
export interface AdminPriceTierDTO {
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
  reference_video_unit_price_microcredits?: number
  reference_video_output_token_price_microcredits?: number
  price_configured: boolean
  enabled: boolean
  price_version: number
  created_at?: string
  updated_at?: string
}

/** 批量改价补丁：仅显式下发的列被更新，其余列保持不变（后端 nil 语义）。 */
export interface ChannelModelPricePatchDTO {
  unit_price_microcredits?: number
  input_token_price_microcredits?: number
  output_token_price_microcredits?: number
}

/** 批量操作回执：真实受影响行数。 */
export interface ChannelModelBatchResultDTO {
  updated: number
}

/**
 * 渠道写表单 wire 形状（对齐后端 `ChannelWrite`）。
 * 编辑时 `api_key` / `secret_key` 留空表示保留旧凭证（后端 merge 语义）；
 * 密钥永不在展示 DTO 中回显。
 */
export interface ChannelWriteDTO {
  name: string
  base_url: string
  api_format: string
  concurrency_limit: number
  enabled: boolean
  proxy_url?: string
  models_json?: string
  headers_json?: string
  api_key?: string
  secret_key?: string
}

/** 模型写表单 wire 形状（对齐后端 `ChannelModel` 持久化字段）。 */
export interface ChannelModelWriteDTO {
  channel_id: string
  model_key: string
  provider_model_key?: string
  display_name: string
  channel_label?: string
  tags_json?: string
  description?: string
  sort_order: number
  icon?: string
  capability: string
  protocol: string
  billing_mode?: string
  unit_price_microcredits: number
  input_token_price_microcredits: number
  output_token_price_microcredits: number
  cached_token_price_microcredits: number
  cache_write_token_price_microcredits: number
  price_configured: boolean
  capability_config_json?: string
  price_currency?: string
  capability_version?: number
  catalog_model_key?: string
  reference_video_billing?: string
  enabled: boolean
}

/** 单条近期失败记录。 */
export interface AdminRecentFailureDTO {
  model_key: string
  failure_code: string
  summary: string
  created_at: string
}

/** 渠道健康汇总行（`GET /admin/channel-health`），按读时聚合，无后台轮询。 */
export interface AdminChannelHealthDTO {
  channel_id: string
  channel_name: string
  enabled: boolean
  calls_24h: number
  success_24h: number
  failure_24h: number
  calls_7d: number
  success_7d: number
  failure_7d: number
  last_failure_at: string
  recent_failures: AdminRecentFailureDTO[]
}

/**
 * 模型级健康快照（`GET /admin/channel-models/health`），按 channel_id 可选过滤。
 * 成功率为 omitempty（无请求时不下发），recent_results 以 newest first 排列。
 */
export interface AdminChannelModelHealthDTO {
  channel_id: string
  channel_name: string
  model_key: string
  requests_24h: number
  succeeded_24h: number
  failed_24h: number
  success_rate_24h?: number | null
  requests_7d: number
  succeeded_7d: number
  failed_7d: number
  success_rate_7d?: number | null
  p95_latency_ms_24h: number
  recent_results: boolean[]
  last_error_code?: string
  last_failed_at?: string
  last_called_at?: string
}

/** 上游模型候选（`POST /admin/channels/{id}/upstream-fetch`）。 */
export interface UpstreamCandidateDTO {
  model_key: string
  display_name: string
  capability: string
  protocol: string
}

/** 上游连接 / 模型探测结果（`POST /admin/channel-models/{id}/probe`）。 */
export interface ProbeResultDTO {
  ok: boolean
  detail: string
  probed_at: string
}

// ---------------------------------------------------------------------------
// 调用日志读轴 DTO
// ---------------------------------------------------------------------------

/** 一条脱敏后的上游调用记录（后端 `ApiCallLog`）。 */
export interface CallLogRecord {
  id: string
  user_id: string
  trace_id: string
  request_id: string
  channel_id: string
  task_id: string
  provider_request_id: string
  capability: string
  protocol: string
  model: string
  operation: string
  method: string
  endpoint_path: string
  status: string
  http_status: number
  latency_ms: number
  error_summary: string
  created_at: string
  /** 关联媒体资源标识；无媒体记录时缺省。 */
  media_resource_id?: string
  /** 媒体类型：image / video / audio。 */
  media_kind?: string
  /** 媒体原始文件名。 */
  media_name?: string
}

/** 分页回执（后端 `CallLogPage`）。 */
export interface CallLogPage {
  items: CallLogRecord[]
  total: number
  page: number
}

/** 聚合统计（后端 `CallLogStats`）。 */
export interface CallLogStats {
  total: number
  succeeded: number
  failed: number
  avg_latency_ms: number
}

// ---------------------------------------------------------------------------
// 运行总览分析 DTO（`GET /admin/api-logs/analytics`）
// ---------------------------------------------------------------------------

/** 总览 KPI 汇总；`success_rate` 0..1，无请求时为 null。 */
export interface CallLogAnalyticsKpi {
  total: number
  succeeded: number
  failed: number
  success_rate: number | null
  avg_latency_ms: number
  p95_latency_ms: number
  unique_users: number
}

/** 按日趋势点。 */
export interface CallLogAnalyticsTrendPoint {
  day: string
  requests: number
  succeeded: number
  failed: number
  success_rate: number
  avg_latency_ms: number
}

/** 按模型聚合统计行。 */
export interface CallLogAnalyticsModelStat {
  model: string
  capability: string
  requests: number
  succeeded: number
  failed: number
  success_rate: number
  unique_users: number
  avg_latency_ms: number
}

/** 按用户聚合统计行。 */
export interface CallLogAnalyticsUserStat {
  user_id: string
  requests: number
  succeeded: number
  failed: number
  success_rate: number
  last_seen_at: string
}

/** 失败归因聚合行。 */
export interface CallLogAnalyticsFailureStat {
  model: string
  capability: string
  error_summary: string
  count: number
  last_seen_at: string
}

/** 运行总览分析回执；空集合为 `[]`，models/users/failures 后端截断 ≤50。 */
export interface CallLogAnalytics {
  from: string
  to: string
  kpi: CallLogAnalyticsKpi
  trend: CallLogAnalyticsTrendPoint[]
  models: CallLogAnalyticsModelStat[]
  users: CallLogAnalyticsUserStat[]
  failures: CallLogAnalyticsFailureStat[]
}

/** 调用日志读轴筛选；空值 / 未定义 / 空串省略不下发。 */
export interface CallLogQuery {
  page?: number
  page_size?: number
  user_id?: string
  channel_id?: string
  model?: string
  capability?: string
  status?: string
  keyword?: string
  /** 起始时间（含），RFC3339 / RFC3339Nano；后端解析失败会回 400。 */
  from?: string
  /** 结束时间（含），RFC3339 / RFC3339Nano。 */
  to?: string
}

// ---------------------------------------------------------------------------
// 配置导入导出（凭证无关的可移植信封，camelCase 对齐后端 wire）
// ---------------------------------------------------------------------------

/** 后台渠道配置导出信封顶层。 */
export interface ChannelTransferFileDTO {
  format: string
  version: number
  exportedAt: string
  channels: ChannelTransferChannelDTO[]
}

/** 导出信封中的单个渠道（不含任何凭证）。 */
export interface ChannelTransferChannelDTO {
  name: string
  baseUrl: string
  apiFormat?: string
  sortOrder: number
  enabled: boolean
  concurrencyLimit: number
  proxyUrl?: string
  catalogProviderId?: string
  models: ChannelTransferModelDTO[]
}

/** 导出信封中的单个渠道模型。 */
export interface ChannelTransferModelDTO {
  modelKey: string
  providerModelKey?: string
  displayName: string
  channelLabel?: string
  tags?: string
  description?: string
  icon?: string
  sortOrder: number
  capability: string
  protocol: string
  billingMode?: string
  unitPriceMicrocredits: number
  inputTokenPriceMicrocredits: number
  outputTokenPriceMicrocredits: number
  cachedTokenPriceMicrocredits: number
  cacheWriteTokenPriceMicrocredits: number
  referenceVideoUnitPriceMicrocredits?: number
  referenceVideoOutputTokenPriceMicrocredits?: number
  priceConfigured: boolean
  enabled: boolean
  priceCurrency?: string
  capabilityConfig?: string
  referenceVideoBilling?: string
  priceTiers?: ChannelTransferTierDTO[]
}

/** 导出信封中的单个定价档。 */
export interface ChannelTransferTierDTO {
  selector?: string
  resolution?: string
  videoSeconds?: number
  providerModelKey?: string
  billingMode?: string
  unitPriceMicrocredits: number
  inputTokenPriceMicrocredits: number
  outputTokenPriceMicrocredits: number
  cachedTokenPriceMicrocredits: number
  cacheWriteTokenPriceMicrocredits: number
  tokenPriceRulesEnabled: boolean
  tokenPriceRules?: string
  referenceVideoUnitPriceMicrocredits?: number
  referenceVideoOutputTokenPriceMicrocredits?: number
  priceConfigured: boolean
  enabled: boolean
  priceVersion?: number
}

/** 导入回执：逐渠道成败与计数，不以 boolean 含糊表达。 */
export interface ChannelTransferResultDTO {
  createdChannels: string[]
  updatedChannels: string[]
  savedModels: number
  savedTiers: number
  errors: string[]
}

// ---------------------------------------------------------------------------
// 错误分类
// ---------------------------------------------------------------------------

export type ChannelAdminErrorCode =
  | 'invalid'
  | 'unauthenticated'
  | 'forbidden'
  | 'not_found'
  | 'conflict'
  | 'unavailable'
  | 'route'
  | 'method'
  | 'aborted'
  | 'network'
  | 'unknown'

/** 能力包分类化失败：保留 HTTP 状态与后端原始 code，不解析 message 做分支。 */
export interface ChannelAdminError {
  kind: ChannelAdminErrorCode
  status: number
  code: string
  message: string
}

/**
 * channeladmin 能力包 wire 合同（后端 DTO 形状镜像）。
 *
 * 这里只声明线上 JSON 形状，不含业务规则；适配器负责 DTO ↔ 端口类型翻译。
 * 字段名对齐后端 Go json tag，后端补 tag / 改名时需同步本文件。
 *
 * 安全口径：日志只持久化元数据与脱敏后的错误摘要，前端不接收、不展示请求 / 响应报文。
 */

/** 模型展示标签：自由文本加可选颜色键（与后端 `ModelTag` 同形）。 */
export interface ChannelModelTagDTO {
  text: string
  color: string
}

/** 价格档选择器（与后端 `PriceTierSelector` 同形）；空字段省略不下发。 */
export interface PriceTierSelectorDTO {
  resolution?: string
  video_seconds?: number
  provider_model_key?: string
  billing_mode?: string
  reference_video?: boolean
  reference_seconds?: number
  attributes?: Record<string, unknown>
}

/** 上游能力配置快照：后端以 `json.RawMessage` 透传，前端不解释结构。 */
export type CapabilityConfigDTO = Record<string, unknown>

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
  models?: string[]
  retired_models?: string[]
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
  tags?: ChannelModelTagDTO[]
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
  capability_config?: CapabilityConfigDTO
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
  selector: PriceTierSelectorDTO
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
  token_price_rules?: Record<string, unknown>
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
  models?: string[]
  headers?: Record<string, string>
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
  tags?: ChannelModelTagDTO[]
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
  capability_config?: CapabilityConfigDTO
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
  channel_name?: string
  task_id: string
  provider_request_id: string
  capability: string
  protocol: string
  model: string
  /** 模型展示名（只读投影；缺失为空串，未命中不造值）。 */
  model_name?: string
  /** 模型编码（只读投影；缺失为空串，未命中不造值）。 */
  model_code?: string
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
  /** 账单订单标识；无投影时缺省。 */
  billing_order_id?: string
  /** 预授权额度（微积分）；无投影时为 null / 缺省，不伪造 0。 */
  reserved_microcredits?: number | null
  /** 实际扣减额度（微积分）；无投影时为 null / 缺省。 */
  actual_microcredits?: number | null
  /** 成本额度（微积分）；无投影时为 null / 缺省。 */
  cost_microcredits?: number | null
  /** 账单状态；无投影时为 null / 缺省。 */
  billing_status?: string | null
  /** 用量是否可用；无投影时为 null / 缺省。 */
  usage_available?: boolean | null
  input_tokens?: number | null
  output_tokens?: number | null
  cached_tokens?: number | null
  cache_write_tokens?: number | null
  /** 任务状态；无任务事实投影时为 null / 缺省。 */
  task_status?: string | null
  media_stage?: string | null
  provider_status?: string | null
  poll_count?: number | null
  /** 用户展示名；未知用户缺省。 */
  user_display_name?: string
  /** 上游基础地址；缺省。 */
  upstream_base_url?: string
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
  p50_latency_ms: number
  p95_latency_ms: number
}

/** 按用户聚合统计行。 */
export interface CallLogAnalyticsUserStat {
  user_id: string
  requests: number
  succeeded: number
  failed: number
  success_rate: number
  last_seen_at: string
  top_models: string[]
  user_display_name?: string
}

/** 失败归因聚合行。 */
export interface CallLogAnalyticsFailureStat {
  model: string
  capability: string
  error_summary: string
  error_type: string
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
  operation?: string
  /** 起始时间（含），RFC3339 / RFC3339Nano；后端解析失败会回 400。 */
  from?: string
  /** 结束时间（含），RFC3339 / RFC3339Nano。 */
  to?: string
}

// ---------------------------------------------------------------------------
// 调用日志媒体恢复写轴 DTO（`POST /admin/api-logs/{id}/recover-media` 等）
// ---------------------------------------------------------------------------

/** 恢复决策词表：`restore_charge` 重充后重排（金额必须为正）；`waive` 免款重排（金额必须为 0）。 */
export type CallLogRecoveryDecision = 'restore_charge' | 'waive'

/** 单条媒体恢复请求；actor 由后端管理门禁解析，不进入请求体。 */
export interface CallLogMediaRecoveryRequestDTO {
  decision: CallLogRecoveryDecision
  /** 重充额度（微积分）；`waive` 时省略。 */
  amount_microcredits?: number
  /** 恢复原因（必填）。 */
  reason: string
  idempotency_key?: string
}

/** 单条恢复结果投影。 */
export interface CallLogMediaRecoveryResultDTO {
  log_id: string
  task_id?: string
  order_id?: string
  status: string
  replayed: boolean
}

/** 批量恢复条目（按日志 id 寻址；task_id 由后端从日志解析）。 */
export interface CallLogMediaRecoveryBatchItemDTO {
  log_id: string
  decision: CallLogRecoveryDecision
  amount_microcredits?: number
  reason: string
  idempotency_key?: string
}

/** 批量恢复请求；单次上限对齐后端 `MaxMediaRecoveryBatchSize`（50）。 */
export interface CallLogMediaRecoveryBatchRequestDTO {
  items: CallLogMediaRecoveryBatchItemDTO[]
}

/** 批量回执稳定错误码（与后端 `api.ReceiptError*` 常量词汇一致；未知码由展示层回退通用失败文案）。 */
export type CallLogReceiptErrorCode =
  | 'invalid_request'
  | 'call_log_not_found'
  | 'call_log_no_task'
  | 'task_recovery_failed'
  | 'recovery_conflict'

/** 批量回执：`result` 与 `error` 恰有其一；`error` 为稳定错误码。 */
export interface CallLogMediaRecoveryReceiptDTO {
  log_id: string
  task_id?: string
  result?: CallLogMediaRecoveryResultDTO
  error?: CallLogReceiptErrorCode
}

/** 批量恢复部分成功回执；`items` 永不为空。 */
export interface CallLogMediaRecoveryBatchResultDTO {
  items: CallLogMediaRecoveryReceiptDTO[]
}

/** URL 转存恢复请求；actor 由后端管理门禁解析，不进入请求体。 */
export interface CallLogUrlRecoveryRequestDTO {
  /** 待转存的上游媒体 URL（仅 http/https，host 非空）。 */
  url: string
  /** 上游请求 ID（可选；后端可从日志解析时省略）。 */
  provider_request_id?: string
  decision: CallLogRecoveryDecision
  /** 重充额度（微积分）；`waive` 时省略。 */
  amount_microcredits?: number
  /** 恢复原因（必填）。 */
  reason: string
  idempotency_key?: string
}

/** URL 转存恢复结果投影（与媒体恢复回执同形）。 */
export interface CallLogUrlRecoveryResultDTO {
  log_id: string
  task_id?: string
  order_id?: string
  status: string
  replayed: boolean
}

/** query-task 命中的关联媒体资源标识（只读投影）。 */
export interface CallLogQueryUpstreamResourceDTO {
  id: string
  kind: string
  role: string
  name: string
}

/** query-task 单条结果投影（旧字段 stage / poll_count / summary 已无事实源，不再下发）。 */
export interface CallLogQueryUpstreamResultDTO {
  task_id?: string
  order_id?: string
  provider_request_id?: string
  status?: string
  provider_status?: string
  recovered: boolean
  replayed?: boolean
  resource?: CallLogQueryUpstreamResourceDTO
}

/** query-task 单条输入；actor 由后端管理门禁解析，不进入请求体。 */
export interface CallLogQueryUpstreamInputDTO {
  provider_request_id?: string
  decision?: CallLogRecoveryDecision
  amount_microcredits?: number
  reason?: string
  idempotency_key?: string
}

/** 批量查询条目（按日志 id 寻址）。 */
export interface CallLogQueryUpstreamBatchItemDTO {
  log_id: string
  provider_request_id?: string
  decision?: CallLogRecoveryDecision
  amount_microcredits?: number
  reason?: string
  idempotency_key?: string
}

/** 批量查询请求；单次上限对齐后端批量规模（50）。 */
export interface CallLogQueryUpstreamBatchRequestDTO {
  items: CallLogQueryUpstreamBatchItemDTO[]
}

/** 批量查询回执：`result` 与 `error` 恰有其一；`error` 为稳定错误码。 */
export interface CallLogQueryUpstreamReceiptDTO {
  log_id: string
  task_id?: string
  result?: CallLogQueryUpstreamResultDTO
  error?: CallLogReceiptErrorCode
}

/** 批量查询部分成功回执；`items` 永不为空。 */
export interface CallLogQueryUpstreamBatchResultDTO {
  items: CallLogQueryUpstreamReceiptDTO[]
}

// ---------------------------------------------------------------------------
// 配置导入导出（凭证无关的可移植信封，单套 snake_case wire）
// ---------------------------------------------------------------------------

/** 后台渠道配置导出信封顶层。 */
export interface ChannelTransferFileDTO {
  format: string
  version: number
  exported_at: string
  channels: ChannelTransferChannelDTO[]
}

/** 导出信封中的单个渠道（不含任何凭证）。 */
export interface ChannelTransferChannelDTO {
  name: string
  base_url: string
  api_format?: string
  sort_order: number
  enabled: boolean
  concurrency_limit: number
  proxy_url?: string
  catalog_provider_id?: string
  models: ChannelTransferModelDTO[]
}

/** 导出信封中的单个渠道模型。 */
export interface ChannelTransferModelDTO {
  model_key: string
  provider_model_key?: string
  display_name: string
  channel_label?: string
  tags?: ChannelModelTagDTO[]
  description?: string
  icon?: string
  sort_order: number
  capability: string
  protocol: string
  billing_mode?: string
  unit_price_microcredits: number
  input_token_price_microcredits: number
  output_token_price_microcredits: number
  cached_token_price_microcredits: number
  cache_write_token_price_microcredits: number
  reference_video_unit_price_microcredits?: number
  reference_video_output_token_price_microcredits?: number
  price_configured: boolean
  enabled: boolean
  price_currency?: string
  capability_config?: CapabilityConfigDTO
  reference_video_billing?: string
  price_tiers?: ChannelTransferTierDTO[]
}

/** 导出信封中的单个定价档。 */
export interface ChannelTransferTierDTO {
  selector: PriceTierSelectorDTO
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
  token_price_rules?: Record<string, unknown>
  reference_video_unit_price_microcredits?: number
  reference_video_output_token_price_microcredits?: number
  price_configured: boolean
  enabled: boolean
  price_version?: number
}

/** 导入回执：逐渠道成败与计数，不以 boolean 含糊表达。 */
export interface ChannelTransferResultDTO {
  created_channels: string[]
  updated_channels: string[]
  saved_models: number
  saved_tiers: number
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

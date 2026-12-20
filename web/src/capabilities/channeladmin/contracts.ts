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
  display_name: string
  capability: string
  protocol: string
  enabled: boolean
  sort_order: number
  updated_at: string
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

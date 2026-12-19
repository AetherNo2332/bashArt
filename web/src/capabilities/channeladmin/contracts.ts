/**
 * channeladmin 调用日志能力包对外合同（与后端 `capability/channeladmin` HTTP 面逐条对齐）。
 *
 * 对齐口径（以后端源码为准，不凭想象改 wire）：
 * - 后端 DTO 使用 snake_case JSON 标签（`api/contract.go` 的 `ApiCallLog`）；
 * - 错误体为 `{"code":"channeladmin.xxx","message":"..."}`；
 * - 会话由 HttpOnly session cookie 维持，前端调用必须带 `credentials: 'include'`；
 * - 本文件只放纯类型、错误分类常量，不含 IO / 浏览器 API。
 *
 * 安全口径：日志只持久化元数据与脱敏后的错误摘要，前端不接收、不展示请求 / 响应报文。
 */

// ---------------------------------------------------------------------------
// 响应 DTO（wire 形状，字段名与后端 JSON tag 一致）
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

// ---------------------------------------------------------------------------
// 查询 DTO
// ---------------------------------------------------------------------------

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

export type CallLogErrorCode =
  | 'invalid'
  | 'unauthenticated'
  | 'forbidden'
  | 'not_found'
  | 'unavailable'
  | 'route'
  | 'method'
  | 'aborted'
  | 'network'
  | 'unknown'

/** 能力包分类化失败：保留 HTTP 状态与后端原始 code，不解析 message 做分支。 */
export interface CallLogError {
  kind: CallLogErrorCode
  status: number
  code: string
  message: string
}

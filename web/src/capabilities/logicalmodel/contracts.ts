/**
 * logicalmodel 能力包对外合同（与后端 `capability/logicalmodel` HTTP 面对齐）。
 *
 * 对齐口径：
 * - 后端 DTO 使用 snake_case JSON 标签（`api/contract.go`）；
 * - 错误体为 `{"code":"logicalmodel.xxx","message":"..."}`；
 * - 会话由 HttpOnly session cookie 维持，前端调用必须带 `credentials: 'include'`；
 * - 本文件只放纯类型 + 错误分类常量，不含 IO / 浏览器 API。
 *
 * 本轮仅落地用户分组读轴；分组写面（创建 / 编辑 / 删除 / 渠道绑定）前端尚未接。
 */

// ---------------------------------------------------------------------------
// 响应 DTO（wire 形状，字段名与后端 JSON tag 一致）
// ---------------------------------------------------------------------------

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

// ---------------------------------------------------------------------------
// 能力包 DTO（camelCase 投影）
// ---------------------------------------------------------------------------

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

// ---------------------------------------------------------------------------
// 错误分类
// ---------------------------------------------------------------------------

export type LogicalModelErrorCode =
  | 'invalid'
  | 'unauthenticated'
  | 'forbidden'
  | 'route'
  | 'method'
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

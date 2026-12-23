/**
 * feedback 能力包对外合同（与后端 `capability/feedback/api/contract.go` 逐字对齐）。
 *
 * 对齐口径：
 * - wire DTO 为 snake_case JSON，时间字段为 RFC3339 字符串；
 * - 写操作遵循 CAS 乐观并发：PATCH / archive 携带 `expected_revision`，冲突返 409；
 * - 会话由 HttpOnly session cookie 维持，所有请求 `credentials: 'include'`；
 * - 本文件只含纯类型与错误分类，不含 IO / React / feature 依赖。
 */

export type FeedbackStatus = 'open' | 'in_progress' | 'resolved' | 'archived'
export type FeedbackCategory = 'bug' | 'feature' | 'billing' | 'other' | string

// ---------------------------------------------------------------------------
// wire DTO（snake_case JSON）
// ---------------------------------------------------------------------------

export interface FeedbackItemWire {
  id: string
  user_id: string
  category: FeedbackCategory
  title: string
  content: string
  status: FeedbackStatus
  admin_reply?: string
  replied_by?: string
  replied_at?: string | null
  archived_at?: string | null
  revision: number
  created_at: string
  updated_at: string
}

export interface FeedbackPageWire {
  items: FeedbackItemWire[] | null
  total?: number
  page?: number
  page_size?: number
}

// ---------------------------------------------------------------------------
// 能力包投影 DTO（camelCase）
// ---------------------------------------------------------------------------

export interface FeedbackItem {
  id: string
  userId: string
  category: FeedbackCategory
  title: string
  content: string
  status: FeedbackStatus
  adminReply: string
  repliedBy: string
  repliedAt: string | null
  archivedAt: string | null
  revision: number
  createdAt: string
  updatedAt: string
}

export interface FeedbackPage {
  items: FeedbackItem[]
  total: number
  page: number
  pageSize: number
}

// ---------------------------------------------------------------------------
// 查询与请求 DTO
// ---------------------------------------------------------------------------

export interface CreateFeedbackRequest {
  category: FeedbackCategory
  title: string
  content: string
}

export interface ListMyFeedbacksQuery {
  page?: number
  pageSize?: number
  status?: FeedbackStatus
}

export interface ListAdminFeedbacksQuery {
  page?: number
  pageSize?: number
  status?: FeedbackStatus
  category?: FeedbackCategory
  userId?: string
  keyword?: string
}

export interface UpdateFeedbackRequest {
  status?: FeedbackStatus
  adminReply?: string
}

// ---------------------------------------------------------------------------
// 错误分类
// ---------------------------------------------------------------------------

export type FeedbackErrorCode =
  | 'invalid'
  | 'unauthenticated'
  | 'forbidden'
  | 'not_found'
  | 'conflict'
  | 'method'
  | 'unavailable'
  | 'aborted'
  | 'network'
  | 'unknown'

/** 能力包分类化失败：保留 HTTP 状态与后端原始 code，不解析 message 做分支。 */
export interface FeedbackError {
  kind: FeedbackErrorCode
  status: number
  code: string
  message: string
}

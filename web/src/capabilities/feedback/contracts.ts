/**
 * feedback 能力包 wire 合同（用户反馈提交轴 + 管理员处置轴）。
 *
 * 对齐口径：
 * - wire DTO（`Feedback` / `FeedbackPage` / `MyFeedbackQuery` / `AdminFeedbackQuery` /
 *   `SubmitFeedbackInput` / `HandleFeedbackInput`）由后端声明生成物提供，落点
 *   `./generated/contracts.ts`（`// Code generated` 标记，真源 `feedback/api/contract.go`）；
 *   本文件只转发生成物 wire 类型与错误分类常量，不再手写 wire 接口或查询投影；
 * - 附件只存已入库的资产资源 id，没有 URL / 文件名 / 载荷；本包也不提供下载口径。
 */

// ---------------------------------------------------------------------------
// 响应 / 载荷 DTO（wire 形状，转发自生成物；字段名与后端 JSON tag 一致）
// ---------------------------------------------------------------------------

export type {
  AdminFeedbackQuery,
  Feedback as FeedbackDTO,
  FeedbackPage as FeedbackPageDTO,
  HandleFeedbackInput,
  MyFeedbackQuery,
  SubmitFeedbackInput,
} from './generated/contracts'

// ---------------------------------------------------------------------------
// 错误分类
// ---------------------------------------------------------------------------

export type FeedbackErrorCode =
  | 'invalid'
  | 'unauthenticated'
  | 'forbidden'
  | 'not_found'
  | 'route'
  | 'method'
  | 'unavailable'
  | 'aborted'
  | 'network'
  | 'unknown'

/** 分类化失败：保留 HTTP 状态与后端原始 code，不解析 message 做分支。 */
export interface FeedbackError {
  kind: FeedbackErrorCode
  status: number
  /** 后端原始 wire code；网络失败时为空串。 */
  code: string
  message: string
}

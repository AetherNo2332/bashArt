/**
 * feedback 能力包 wire 合同（用户反馈提交轴 + 管理员处置轴）。
 *
 * 字段名对齐后端 Go json tag（`backend/capability/feedback/api/contract.go`）：
 * 附件只存已入库的资产资源 id，没有 URL / 文件名 / 载荷；本包也不提供下载口径。
 */

/** 一条反馈行（管理面 `GET /admin/feedback` 与 `PATCH /admin/feedback/{id}` 返回整行）。 */
export interface FeedbackDTO {
  id: string
  user_id: string
  title: string
  content: string
  /** 分类：bug / feature / improvement / other（后端常量，非授权判定）。 */
  kind: string
  /** 状态：pending / processing / resolved / closed。 */
  status: string
  admin_note?: string
  /** 管理员对提交人可见的答复；未答复时后端省略。 */
  reply?: string
  /** 当前答复写入时间；未答复时后端省略。 */
  replied_at?: string | null
  handled_by?: string
  /** 首次处置时间；未处置时后端省略。 */
  handled_at?: string | null
  /** 附件资源 id 列表（只读标识，不拉取素材 URL）。 */
  attachment_resource_ids: string[]
  created_at: string
  updated_at: string
}

/** 一页反馈行 + 匹配总数。 */
export interface FeedbackPageDTO {
  items: FeedbackDTO[]
  total: number
  page: number
  page_size: number
}

/**
 * 管理端列表查询（wire snake_case）。
 * status / kind 为空串等价「不过滤」；未知取值由后端判 400。
 */
export interface AdminFeedbackPageQuery {
  page: number
  page_size: number
  status?: string
  kind?: string
  q?: string
}

/** 用户本人列表查询（wire snake_case）。 */
export interface MyFeedbackPageQuery {
  page?: number
  page_size?: number
}

/** 用户提交反馈载荷（wire snake_case）。 */
export interface SubmitFeedbackInput {
  title: string
  content: string
  kind: string
  attachment_resource_ids?: string[]
}

/**
 * 管理端处置载荷：新状态 + 管理员备注。
 *
 * 后端 `AdminNote` 是 `*string`，nil 表示「不改动既有备注」；本包始终显式下发字符串，
 * 空串即清空备注，由调用方决定语义，适配器不替它猜。
 */
export interface FeedbackHandleInput {
  status: string
  admin_note: string
  reply?: string
}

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

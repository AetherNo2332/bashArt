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
  /** 提交时点冻结的用户快照三列（后端 mint，不回查身份表）。 */
  user_name: string
  user_email: string
  contact: string
  title: string
  content: string
  /** 分类：bug / feature / improvement / other（后端常量，非授权判定）。 */
  kind: string
  /** 状态：pending / processing / resolved / closed。 */
  status: string
  /** 内部备注（管理员可见，永不回传给提交人投影）。 */
  admin_note?: string
  /** 对用户可见回复；未写过回复时后端省略。 */
  reply?: string
  /** 回复写入时间；未回复时后端省略 / null。 */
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
 * 用户侧提交载荷（wire snake_case）。归属由后端会话解析，载荷不带 user id / 姓名 / 邮箱；
 * `contact` 为可选联系方式，空串由后端回落快照邮箱 / 用户名；附件只存资源 id。
 */
export interface SubmitFeedbackInput {
  title: string
  content: string
  kind: string
  contact: string
  attachment_resource_ids: string[]
}

/**
 * 管理端列表查询（wire snake_case；`q` = 标题 / 内容 / 联系方式关键字）。
 * status / kind / keyword 为空串等价「不过滤」；未知取值由后端判 400。
 */
export interface AdminFeedbackPageQuery {
  page: number
  page_size: number
  status?: string
  kind?: string
  keyword?: string
}

/**
 * 管理端处置载荷：新状态 + 内部备注 + 对用户可见回复。
 *
 * 后端 `AdminNote` / `Reply` 是 `*string`，nil 表示「不改动既有值」；本包始终显式下发字符串，
 * 空串即清空对应值，由调用方决定语义，适配器不替它猜。
 */
export interface FeedbackHandleInput {
  status: string
  admin_note: string
  /** 可见回复；缺省表示本次不改动既有回复（后端 nil 语义）。 */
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

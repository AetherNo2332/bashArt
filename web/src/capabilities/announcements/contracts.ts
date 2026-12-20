/**
 * announcements 能力包 wire 合同（与后端 capability/announcements/api 对齐）。
 *
 * 只声明形状，不含 IO；字段名沿用后端 snake_case wire，适配器在端口边界做翻译。
 */

export type AnnouncementsErrorCode =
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

export interface AnnouncementsError {
  kind: AnnouncementsErrorCode
  status: number
  code: string
  message: string
}

/** 系统公告 wire 行。 */
export interface AnnouncementDTO {
  id: string
  title: string
  content: string
  image_resource_id: string
  level: string
  pinned: boolean
  status: string
  created_by: string
  /** 服务端持久化版本：创建为 1，每次更新 / 关闭递增；用于写回执真实回读。 */
  revision: number
  published_at: string
  closed_at: string | null
  created_at: string
  updated_at: string
}

/** 后台公告分页 wire。 */
export interface AnnouncementPageDTO {
  items: AnnouncementDTO[]
  total: number
  page: number
  page_size: number
}

/** 横幅标题分段 wire。 */
export interface BannerTitleRunDTO {
  text: string
  font_size: number
  font_weight: string
  font_family: string
  color: string
}

/** 常驻通知横幅 wire 行。 */
export interface BannerDTO {
  id: string
  title: string
  title_runs: BannerTitleRunDTO[]
  notice_type: string
  link: string
  status: string
  sort_order: number
  starts_at: string | null
  ends_at: string | null
  created_by: string
  /** 服务端持久化版本：创建为 1，每次更新递增；用于写回执真实回读。 */
  revision: number
  created_at: string
  updated_at: string
}

/** 后台横幅分页 wire。 */
export interface BannerPageDTO {
  items: BannerDTO[]
  total: number
  page: number
  page_size: number
}

/**
 * 登录用户公告 feed 行（GET /announcements）。
 *
 * 后端在公告行上内嵌调用方已读时间：未读时 `read_at` 被 omitempty 省略，
 * 已读时为 RFC3339 时间串。其余字段与后台公告行同源。
 */
export type AnnouncementFeedItemDTO = Omit<AnnouncementDTO, 'closed_at' | 'image_resource_id'> & {
  /** 后端 `image_resource_id` 为 omitempty：无图时省略。 */
  image_resource_id?: string
  /** 后端 `closed_at` 为 omitempty：feed 只含 active 公告，正常不出现该字段。 */
  closed_at?: string | null
  /** 调用方已读时间；未读时后端 omitempty 省略。 */
  read_at?: string | null
}

/**
 * 登录用户公告 feed（GET /announcements）。
 *
 * 与后台分页不同：用户 feed 无分页参数，直接返回完整列表与未读数；
 * 未登录由后端回 401 `announcements.unauthenticated`，由调用方决定游客态。
 */
export interface AnnouncementFeedDTO {
  items: AnnouncementFeedItemDTO[]
  unread_count: number
}

/** 标记已读提交载荷（POST /announcements/read）：body 真实字段为 `announcement_ids`。 */
export interface AnnouncementMarkReadInput {
  announcement_ids: string[]
}

/** 标记已读回执（POST /announcements/read）：成功时 `marked_read` 为 true。 */
export interface AnnouncementMarkReadReceiptDTO {
  marked_read: boolean
}

/**
 * 公开活动横幅列表（GET /banner-announcements）。
 *
 * 仅返回当前 active 的横幅，无需登录，无分页/筛选 query；按后端排序原样给出。
 */
export interface ActiveBannerListDTO {
  items: BannerDTO[]
}

/** 后台列表查询参数（全部可选，缺省由后端兜底）。 */
export interface AnnouncementQuery {
  page?: number
  page_size?: number
  keyword?: string
  status?: string
}

/** 公告创建/编辑提交载荷（wire snake_case，与后端 Create/UpdateAnnouncementInput 对齐）。 */
export interface AnnouncementWriteInput {
  title: string
  content: string
  image_resource_id: string
  level: string
  pinned: boolean
}

/** 公告更新提交载荷：与创建同形，另带乐观锁 expected_revision（行内 revision）。 */
export interface AnnouncementUpdateWireInput extends AnnouncementWriteInput {
  expected_revision: number
}

/** 横幅标题分段提交载荷（wire snake_case）。 */
export interface BannerTitleRunWrite {
  text: string
  font_size?: number
  font_weight?: string
  font_family?: string
  color?: string
}

/** 横幅创建/编辑提交载荷（wire snake_case，与后端 Create/UpdateBannerInput 对齐）。 */
export interface BannerWriteInput {
  title: string
  title_runs: BannerTitleRunWrite[]
  notice_type: string
  link: string
  status: string
  sort_order: number
  starts_at: string | null
  ends_at: string | null
}

/** 横幅更新提交载荷：与创建同形，另带乐观锁 expected_revision（行内 revision）。 */
export interface BannerUpdateWireInput extends BannerWriteInput {
  expected_revision: number
}

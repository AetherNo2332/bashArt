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

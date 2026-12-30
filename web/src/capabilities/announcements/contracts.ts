/**
 * announcements 能力包 wire 合同（系统公告 + 常驻横幅；与后端 capability/announcements/api 对齐）。
 *
 * 对齐口径：
 * - wire DTO 由后端声明生成物提供，落点 `./generated/contracts.ts`（`// Code generated`
 *   标记，真源 `backend/capability/announcements/api/contract.go`）；本文件以 `*Wire` 别名
 *   转发，DTO 投影派生自 wire 别名，不再手写 wire 字段清单；
 * - 本文件保留前端投影（可空 / 必填口径与旧包内形状一致）与错误分类常量；
 * - 只声明形状，不含 IO；字段名沿用后端 snake_case wire，适配器在端口边界做翻译。
 */

// ---------------------------------------------------------------------------
// wire DTO（转发自生成物；字段名与后端 Go json tag 一致）
// ---------------------------------------------------------------------------

import type {
  ActiveBannerList as ActiveBannerListWire,
  AdminAnnouncementPage as AdminAnnouncementPageWire,
  AdminAnnouncementQuery as AdminAnnouncementQueryWire,
  AdminBannerPage as AdminBannerPageWire,
  Announcement as AnnouncementWire,
  AnnouncementFeed as AnnouncementFeedWire,
  AnnouncementFeedItem as AnnouncementFeedItemWire,
  BannerAnnouncement as BannerAnnouncementWire,
  BannerTitleRun as BannerTitleRunWire,
  CreateAnnouncementInput as CreateAnnouncementInputWire,
  CreateBannerInput as CreateBannerInputWire,
  MarkReadInput as MarkReadInputWire,
  MarkReadResult as MarkReadResultWire,
  UpdateAnnouncementInput as UpdateAnnouncementInputWire,
  UpdateBannerInput as UpdateBannerInputWire,
} from './generated/contracts'

export type {
  ActiveBannerListWire,
  AdminAnnouncementPageWire,
  AdminAnnouncementQueryWire,
  AdminBannerPageWire,
  AnnouncementWire,
  AnnouncementFeedWire,
  AnnouncementFeedItemWire,
  BannerAnnouncementWire,
  BannerTitleRunWire,
  CreateAnnouncementInputWire,
  CreateBannerInputWire,
  MarkReadInputWire,
  MarkReadResultWire,
  UpdateAnnouncementInputWire,
  UpdateBannerInputWire,
}

// ---------------------------------------------------------------------------
// 公告 / 横幅 DTO 投影（派生自 wire 别名；可空口径与既有前端形状一致）
// ---------------------------------------------------------------------------

/** 系统公告 wire 行；`image_resource_id` / `closed_at` 口径与旧投影一致。 */
export type AnnouncementDTO = Omit<AnnouncementWire, 'image_resource_id' | 'closed_at'> & {
  image_resource_id: string
  closed_at: string | null
}

/** 后台公告分页 wire。 */
export type AnnouncementPageDTO = Omit<AdminAnnouncementPageWire, 'items'> & {
  items: AnnouncementDTO[]
}

/** 横幅标题分段 wire；尺寸 / 字号 / 字重 / 族 / 颜色在前端投影中全必填。 */
export type BannerTitleRunDTO = Required<BannerTitleRunWire>

/** 常驻通知横幅 wire 行；`title_runs` / `link` / `starts_at` / `ends_at` 口径与旧投影一致。 */
export type BannerDTO = Omit<
  BannerAnnouncementWire,
  'title_runs' | 'link' | 'starts_at' | 'ends_at'
> & {
  title_runs: BannerTitleRunDTO[]
  link: string
  starts_at: string | null
  ends_at: string | null
}

/** 后台横幅分页 wire。 */
export type BannerPageDTO = Omit<AdminBannerPageWire, 'items'> & {
  items: BannerDTO[]
}

/**
 * 登录用户公告 feed 行（GET /announcements）。
 *
 * 后端在公告行上内嵌调用方已读时间：未读时 `read_at` 被 omitempty 省略，
 * 已读时为 RFC3339 时间串；`closed_at` 为 omitempty，feed 只含 active 公告，正常不出现。
 */
export type AnnouncementFeedItemDTO = Omit<AnnouncementFeedItemWire, 'closed_at' | 'read_at'> & {
  closed_at?: string | null
  read_at?: string | null
}

/**
 * 登录用户公告 feed（GET /announcements）。
 *
 * 与后台分页不同：用户 feed 无分页参数，直接返回完整列表与未读数；
 * 未登录由后端回 401 `announcements.unauthenticated`，由调用方决定游客态。
 */
export type AnnouncementFeedDTO = Omit<AnnouncementFeedWire, 'items'> & {
  items: AnnouncementFeedItemDTO[]
}

/** 标记已读提交载荷（POST /announcements/read）：body 真实字段为 `announcement_ids`。 */
export type AnnouncementMarkReadInput = MarkReadInputWire

/** 标记已读回执（POST /announcements/read）：成功时 `marked_read` 为 true。 */
export type AnnouncementMarkReadReceiptDTO = MarkReadResultWire

/**
 * 公开活动横幅列表（GET /banner-announcements）。
 *
 * 仅返回当前 active 的横幅，无需登录，无分页/筛选 query；按后端排序原样给出。
 */
export type ActiveBannerListDTO = Omit<ActiveBannerListWire, 'items'> & {
  items: BannerDTO[]
}

/** 后台列表查询参数（全部可选，缺省由后端兜底）。 */
export type AnnouncementQuery = AdminAnnouncementQueryWire

/** 公告创建提交载荷（wire snake_case，与后端 CreateAnnouncementInput 对齐）。 */
export type AnnouncementWriteInput = CreateAnnouncementInputWire

/** 公告更新提交载荷：与创建同形，另带乐观锁 expected_revision（行内 revision）。 */
export type AnnouncementUpdateWireInput = UpdateAnnouncementInputWire

/** 横幅标题分段提交载荷（wire snake_case）。 */
export type BannerTitleRunWrite = BannerTitleRunWire

/** 横幅创建提交载荷（wire snake_case，与后端 CreateBannerInput 对齐）。 */
export type BannerWriteInput = CreateBannerInputWire

/** 横幅更新提交载荷：与创建同形，另带乐观锁 expected_revision（行内 revision）。 */
export type BannerUpdateWireInput = UpdateBannerInputWire

// ---------------------------------------------------------------------------
// 错误分类
// ---------------------------------------------------------------------------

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

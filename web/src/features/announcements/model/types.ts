/**
 * announcements 域自有模型（纯类型，无 IO / 无 React）。
 *
 * 能力包 wire DTO 在 app 装配层被翻译成本域模型；feature 不直接依赖能力包合同。
 * 列表顺序由后端决定，前端不重排、不补造条目。
 */

/** 顶栏公告入口使用的会话快照；由 app 装配层从身份会话投影而来。 */
export type AnnouncementsSession = 'loading' | 'guest' | 'user'

/** 一条登录用户可见的公告（已读状态来自后端 feed 的 read_at）。 */
export interface AnnouncementItem {
  id: string
  title: string
  content: string
  /** 展示分级 vocabulary（info / success / warning / critical），不参与任何授权判断。 */
  level: string
  pinned: boolean
  /** 已读时间；null 表示未读。 */
  readAt: string | null
  /** 发布时间（RFC3339 串，来自 wire `published_at`）。 */
  publishedAt: string
}

/** 登录用户公告 feed 与未读数。 */
export interface AnnouncementFeed {
  items: AnnouncementItem[]
  unreadCount: number
}

/** 一条横幅标题分段（样式字段可空；未设置由后端白名单兜底）。 */
export interface BannerTitleRun {
  text: string
  font_size?: number
  font_weight?: string
  font_family?: string
  color?: string
}

/** 一条公开 active 横幅。 */
export interface AnnouncementBannerItem {
  id: string
  title: string
  titleRuns: BannerTitleRun[]
  link: string
  noticeType: string
  sortOrder: number
  startsAt: string | null
  endsAt: string | null
}

/**
 * 读取 feed 的分类结果。
 *
 * - `unauthenticated`：会话失效 / 未登录，调用方安静隐藏入口，不展示错误态；
 * - `unavailable`：其它失败（网络、503、403 等），调用方给温和空态；
 * - `ok`：后端真实 feed（可能为空）。
 */
export type AnnouncementFeedResult =
  | { status: 'ok'; feed: AnnouncementFeed }
  | { status: 'unauthenticated' }
  | { status: 'unavailable' }

/** 标记已读的分类结果；只有服务端确认 `marked_read` 才返回 `marked`。 */
export type AnnouncementMarkReadResult =
  | { status: 'marked' }
  | { status: 'unauthenticated' }
  | { status: 'unavailable' }

/** 公开横幅读取的分类结果；空列表为 `ok`，失败为 `unavailable`。 */
export type AnnouncementBannersResult =
  | { status: 'ok'; banners: AnnouncementBannerItem[] }
  | { status: 'unavailable' }

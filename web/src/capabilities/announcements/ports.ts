/**
 * announcements 能力包客户端端口（按能力轴拆分，不打包依赖袋）。
 *
 * - 一条能力轴一个接口；消费方只注入自己需要的端口；
 * - 端口参数 / 返回值只收本包自有类型，不引用 features / app / 其它能力包类型；
 * - 端口只声明形状，不含 IO 实现；真实 HTTP 适配在 `adapter.ts`。
 */

import type {
  ActiveBannerListDTO,
  AnnouncementFeedDTO,
  AnnouncementPageDTO,
  AnnouncementQuery,
  AnnouncementMarkReadReceiptDTO,
  AnnouncementWriteInput,
  BannerPageDTO,
  BannerWriteInput,
} from './contracts'

/** 管理面轴：后台公告与常驻横幅读 + 写链路（CRUD / 关闭）。 */
export interface AnnouncementsAdminPort {
  /** 分页读取系统公告。 */
  listAnnouncements(query?: AnnouncementQuery, signal?: AbortSignal): Promise<AnnouncementPageDTO>

  /** 分页读取常驻通知横幅。 */
  listBanners(query?: AnnouncementQuery, signal?: AbortSignal): Promise<BannerPageDTO>

  /** 发布一条公告。 */
  createAnnouncement(
    input: AnnouncementWriteInput,
    signal?: AbortSignal,
  ): Promise<AnnouncementPageDTO['items'][number]>

  /** 局部更新一条公告；expectedRevision 必须等于行内 revision，陈旧版本被拒绝为 conflict。 */
  updateAnnouncement(
    id: string,
    input: AnnouncementWriteInput,
    expectedRevision: number,
    signal?: AbortSignal,
  ): Promise<AnnouncementPageDTO['items'][number]>

  /** 关闭一条公告（不再出现在登录用户 feed，后台列表保留）；须携带行内 revision。 */
  closeAnnouncement(
    id: string,
    expectedRevision: number,
    signal?: AbortSignal,
  ): Promise<AnnouncementPageDTO['items'][number]>

  /** 新建一条常驻横幅。 */
  createBanner(
    input: BannerWriteInput,
    signal?: AbortSignal,
  ): Promise<BannerPageDTO['items'][number]>

  /** 更新一条常驻横幅；expectedRevision 必须等于行内 revision，陈旧版本被拒绝为 conflict。 */
  updateBanner(
    id: string,
    input: BannerWriteInput,
    expectedRevision: number,
    signal?: AbortSignal,
  ): Promise<BannerPageDTO['items'][number]>

  /** 删除一条常驻横幅。 */
  deleteBanner(id: string, signal?: AbortSignal): Promise<void>
}

/**
 * 登录用户公告轴：读本人 feed + 标记已读。
 *
 * 这条轴只服务已登录用户；401 `announcements.unauthenticated` 原样抛出，
 * 由调用方决定安静隐藏或引导登录，不在这里伪造空 feed。
 */
export interface AnnouncementsUserPort {
  /** 读取登录用户公告 feed（无分页/筛选参数，与后端 `GET /announcements` 一致）。 */
  getFeed(signal?: AbortSignal): Promise<AnnouncementFeedDTO>

  /** 标记指定公告已读（body 真实形状 `{ announcement_ids }`）。 */
  markRead(announcementIds: string[], signal?: AbortSignal): Promise<AnnouncementMarkReadReceiptDTO>
}

/**
 * 公开横幅轴：无需登录即可读取当前 active 的常驻横幅。
 *
 * 与后台横幅分页分离；错误同样分类化抛出，调用方按温和降级处理。
 */
export interface AnnouncementsPublicBannerPort {
  /** 读取当前 active 横幅（`GET /banner-announcements`，返回 `{ items }`）。 */
  listActiveBanners(signal?: AbortSignal): Promise<ActiveBannerListDTO>
}

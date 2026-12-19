/**
 * announcements 能力包客户端端口（按能力轴拆分，不打包依赖袋）。
 *
 * - 一条能力轴一个接口；消费方只注入自己需要的端口；
 * - 端口参数 / 返回值只收本包自有类型，不引用 features / app / 其它能力包类型；
 * - 端口只声明形状，不含 IO 实现；真实 HTTP 适配在 `adapter.ts`。
 */

import type {
  AnnouncementPageDTO,
  AnnouncementQuery,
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

  /** 局部更新一条公告。 */
  updateAnnouncement(
    id: string,
    input: AnnouncementWriteInput,
    signal?: AbortSignal,
  ): Promise<AnnouncementPageDTO['items'][number]>

  /** 关闭一条公告（不再出现在登录用户 feed，后台列表保留）。 */
  closeAnnouncement(id: string, signal?: AbortSignal): Promise<AnnouncementPageDTO['items'][number]>

  /** 新建一条常驻横幅。 */
  createBanner(
    input: BannerWriteInput,
    signal?: AbortSignal,
  ): Promise<BannerPageDTO['items'][number]>

  /** 更新一条常驻横幅。 */
  updateBanner(
    id: string,
    input: BannerWriteInput,
    signal?: AbortSignal,
  ): Promise<BannerPageDTO['items'][number]>

  /** 删除一条常驻横幅。 */
  deleteBanner(id: string, signal?: AbortSignal): Promise<void>
}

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
  BannerPageDTO,
} from './contracts'

/** 管理面轴：后台公告与常驻横幅分页读取（写链路不在本轮前端闭环内）。 */
export interface AnnouncementsAdminPort {
  /** 分页读取系统公告。 */
  listAnnouncements(query?: AnnouncementQuery, signal?: AbortSignal): Promise<AnnouncementPageDTO>

  /** 分页读取常驻通知横幅。 */
  listBanners(query?: AnnouncementQuery, signal?: AbortSignal): Promise<BannerPageDTO>
}

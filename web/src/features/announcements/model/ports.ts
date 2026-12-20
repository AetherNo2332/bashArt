import type {
  AnnouncementBannersResult,
  AnnouncementFeedResult,
  AnnouncementMarkReadResult,
} from './types'

/**
 * 登录用户公告轴端口（纯类型声明）。
 *
 * 只服务已登录用户：读取本人 feed、标记已读。适配器由 app 装配层注入；
 * 未登录 / 会话失效由结果判别联合的 `unauthenticated` 诚实表达，不在域内吞错或造假数据。
 */
export interface AnnouncementsFeedPort {
  /** 读取登录用户公告 feed。 */
  loadFeed(signal?: AbortSignal): Promise<AnnouncementFeedResult>
  /** 标记指定公告已读；空数组不发起请求。 */
  markRead(announcementIds: string[], signal?: AbortSignal): Promise<AnnouncementMarkReadResult>
}

/**
 * 公开横幅轴端口（纯类型声明）。
 *
 * 横幅无需登录即可读取，游客与登录用户共用同一公开轴；失败时由调用方安静降级。
 */
export interface AnnouncementsBannerPort {
  /** 读取当前 active 的公开横幅。 */
  loadActiveBanners(signal?: AbortSignal): Promise<AnnouncementBannersResult>
}

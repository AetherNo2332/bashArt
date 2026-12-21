/**
 * announcements 域唯一对外门面：只再导出窄接口 / 组件 / 纯类型，不含实现。
 * 装配层只允许 `import ... from '@/features/announcements'`。
 */

export { AnnouncementBanner } from './ui/announcement-banner'
export { AnnouncementFeedEntry } from './ui/announcement-feed-entry'

export { useAnnouncementBanners } from './hooks/use-announcement-banners'
export { useAnnouncementFeed } from './hooks/use-announcement-feed'

export type { AnnouncementsBannerPort, AnnouncementsFeedPort } from './model/ports'
export type {
  AnnouncementBannerItem,
  AnnouncementBannersResult,
  AnnouncementFeed,
  AnnouncementFeedResult,
  AnnouncementItem,
  AnnouncementMarkReadResult,
  AnnouncementsSession,
} from './model/types'

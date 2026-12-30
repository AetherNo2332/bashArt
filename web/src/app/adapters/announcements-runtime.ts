import {
  createAnnouncementsAdapter,
  type AnnouncementFeedItemDTO,
  type AnnouncementsError,
  type AnnouncementsPublicBannerPort,
  type AnnouncementsUserPort,
  type BannerDTO,
} from '@/capabilities/announcements'
import type {
  AnnouncementBannerItem,
  AnnouncementsBannerPort,
  AnnouncementsFeedPort,
  AnnouncementItem,
} from '@/features/announcements'
import { createCapabilityRuntime } from './capability-runtime'

const runtime = createCapabilityRuntime()

/**
 * 装配层单例：管理面路由与工作区外壳公开读轴共用同一实例。
 *
 * 既有导出名与行为保持不变（admin 路由仍消费 `appAnnouncementsAdapter`）；
 * 公开读轴只是同一适配器上的新方法，不需要第二份 baseUrl / fetch 配置。
 */
export const appAnnouncementsAdapter = createAnnouncementsAdapter(runtime)

/** 公开读轴只需要的能力方法子集；测试可注入只实现这三项的 fake。 */
type AnnouncementsPublicSource = Pick<AnnouncementsUserPort, 'getFeed' | 'markRead'> &
  Pick<AnnouncementsPublicBannerPort, 'listActiveBanners'>

function isAnnouncementsError(err: unknown): err is AnnouncementsError {
  return (
    typeof err === 'object' &&
    err !== null &&
    typeof (err as { kind?: unknown }).kind === 'string'
  )
}

function toAnnouncementItem(item: AnnouncementFeedItemDTO): AnnouncementItem {
  return {
    id: item.id,
    title: item.title,
    content: item.content,
    level: item.level,
    pinned: item.pinned === true,
    readAt: typeof item.read_at === 'string' && item.read_at.length > 0 ? item.read_at : null,
    publishedAt: item.published_at,
  }
}

function toBannerItem(banner: BannerDTO): AnnouncementBannerItem {
  return {
    id: banner.id,
    title: banner.title,
    titleRuns: banner.title_runs.map((run) => ({
      text: run.text,
      font_size: run.font_size,
      font_weight: run.font_weight,
      font_family: run.font_family,
      color: run.color,
    })),
    link: typeof banner.link === 'string' ? banner.link : '',
    noticeType: banner.notice_type,
    sortOrder: banner.sort_order,
    startsAt: banner.starts_at ?? null,
    endsAt: banner.ends_at ?? null,
  }
}

/**
 * 登录用户公告轴：能力包 wire DTO → announcements 域模型，分类错误 → 判别结果。
 *
 * 401（及能力包分类出的 `unauthenticated`）映射为 `unauthenticated`，让入口安静隐藏；
 * 403 / 503 / 网络等其它失败映射为 `unavailable`，绝不伪装成空 feed 或已读成功。
 */
export function createAnnouncementsFeedPort(source: AnnouncementsPublicSource): AnnouncementsFeedPort {
  return {
    async loadFeed(signal) {
      try {
        const feed = await source.getFeed(signal)
        return {
          status: 'ok',
          feed: {
            items: Array.isArray(feed.items) ? feed.items.map(toAnnouncementItem) : [],
            unreadCount: typeof feed.unread_count === 'number' ? feed.unread_count : 0,
          },
        }
      } catch (err) {
        if (isAnnouncementsError(err) && err.kind === 'unauthenticated') {
          return { status: 'unauthenticated' }
        }
        return { status: 'unavailable' }
      }
    },

    async markRead(announcementIds, signal) {
      try {
        const receipt = await source.markRead(announcementIds, signal)
        return receipt?.marked_read === true ? { status: 'marked' } : { status: 'unavailable' }
      } catch (err) {
        if (isAnnouncementsError(err) && err.kind === 'unauthenticated') {
          return { status: 'unauthenticated' }
        }
        return { status: 'unavailable' }
      }
    },
  }
}

/** 公开横幅轴：active 横幅 wire → 域模型；任何失败安静降级为 unavailable。 */
export function createAnnouncementsBannerPort(
  source: Pick<AnnouncementsPublicBannerPort, 'listActiveBanners'>,
): AnnouncementsBannerPort {
  return {
    async loadActiveBanners(signal) {
      try {
        const list = await source.listActiveBanners(signal)
        return {
          status: 'ok',
          banners: Array.isArray(list.items) ? list.items.map(toBannerItem) : [],
        }
      } catch {
        return { status: 'unavailable' }
      }
    },
  }
}

/** 工作区外壳注入的公开读轴单例（与 admin 共用 `appAnnouncementsAdapter`）。 */
export const appAnnouncementsFeedPort = createAnnouncementsFeedPort(appAnnouncementsAdapter)
export const appAnnouncementsBannerPort = createAnnouncementsBannerPort(appAnnouncementsAdapter)

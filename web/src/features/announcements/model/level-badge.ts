import type { TagTone } from '@/shared/ui/tag'

/**
 * 公告分级徽标纯投影：level 枚举 → 语义色阶 / 文案 key。
 * 本文件不碰 React、i18n 与端口；具体色值由设计 token 决定。
 */

const LEVEL_TONES: Record<string, TagTone> = {
  info: 'info',
  success: 'success',
  warning: 'warning',
  critical: 'danger',
}

const LEVEL_LABEL_KEYS: Record<string, string> = {
  info: 'announcements.feed.level.info',
  success: 'announcements.feed.level.success',
  warning: 'announcements.feed.level.warning',
  critical: 'announcements.feed.level.critical',
}

/** 公告分级 → 徽标色阶；未知分级回落中性默认色。 */
export function announcementLevelTone(level: string): TagTone {
  return LEVEL_TONES[level] ?? 'default'
}

/** 公告分级 → i18n 文案 key；未知分级回落 info 标签。 */
export function announcementLevelLabelKey(level: string): string {
  return LEVEL_LABEL_KEYS[level] ?? 'announcements.feed.level.info'
}

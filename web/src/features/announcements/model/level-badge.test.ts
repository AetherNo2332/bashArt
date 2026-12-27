import { describe, expect, test } from 'bun:test'
import { announcementLevelLabelKey, announcementLevelTone } from './level-badge'

/**
 * 公告分级徽标纯投影回归：level 枚举 → 色阶 / 文案 key 映射与未知分级回落。
 * 不挂 React、不接端口；文案 key 的真实译文由 i18n 注册表提供。
 */

describe('announcement level badge 投影', () => {
  test('分级 → 色阶映射：critical 落 danger，其余按枚举对齐既有 token', () => {
    expect(announcementLevelTone('info')).toBe('info')
    expect(announcementLevelTone('success')).toBe('success')
    expect(announcementLevelTone('warning')).toBe('warning')
    expect(announcementLevelTone('critical')).toBe('danger')
  })

  test('未知分级回落中性默认色，不编造新色阶', () => {
    expect(announcementLevelTone('nope')).toBe('default')
    expect(announcementLevelTone('')).toBe('default')
  })

  test('分级 → 文案 key 映射与未知回落 info 标签', () => {
    expect(announcementLevelLabelKey('info')).toBe('announcements.feed.level.info')
    expect(announcementLevelLabelKey('success')).toBe('announcements.feed.level.success')
    expect(announcementLevelLabelKey('warning')).toBe('announcements.feed.level.warning')
    expect(announcementLevelLabelKey('critical')).toBe('announcements.feed.level.critical')
    expect(announcementLevelLabelKey('nope')).toBe('announcements.feed.level.info')
  })
})

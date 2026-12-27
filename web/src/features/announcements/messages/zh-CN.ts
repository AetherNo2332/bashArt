/**
 * announcements 域中文文案（纯数据，无逻辑 / 无跨域 import）。
 * 由 scripts/gen-i18n.mjs 汇入唯一运行时注册表。
 */
const messages = {
  'announcements.banner.label': '平台公告横幅',
  'announcements.banner.open': '查看详情',
  'announcements.entry.label': '公告',
  'announcements.entry.unreadLabel': '公告，{count} 条未读',
  'announcements.feed.panelLabel': '系统公告',
  'announcements.feed.title': '系统公告',
  'announcements.feed.loading': '正在加载公告…',
  'announcements.feed.empty': '暂无公告',
  'announcements.feed.emptyHint': '有新的平台公告时会显示在这里。',
  'announcements.feed.unavailable': '公告暂时无法加载',
  'announcements.feed.unavailableHint': '请稍后再试。',
  'announcements.feed.unreadCount': '{count} 条未读',
  'announcements.feed.markAllRead': '全部标为已读',
  'announcements.feed.markReadFailed': '未能标记为已读，请稍后再试。',
  'announcements.feed.pinned': '置顶',
  'announcements.feed.unread': '未读',
  'announcements.feed.level.info': '提示',
  'announcements.feed.level.success': '成功',
  'announcements.feed.level.warning': '警告',
  'announcements.feed.level.critical': '重要',
}

export default messages

import type { GroupId } from '../types'

/**
 * 八组导航定义：侧栏分组、顺序、文案 key 都从这份表派生。
 * 运营监控排在最前（运行总览 / 请求明细 / 登录日志 / 邮件记录 / 系统性能），
 * 与登录后台后最先要看的运行态一致；之后依次是用户、支付、渠道、扩展、电商、
 * 公告资源与系统设置。
 */

export interface GroupMeta {
  id: GroupId
  labelKey: string
  descriptionKey: string
}

export const GROUPS: readonly GroupMeta[] = [
  { id: 'H', labelKey: 'admin.group.analytics', descriptionKey: 'admin.group.analytics.desc' },
  { id: 'A', labelKey: 'admin.group.users', descriptionKey: 'admin.group.users.desc' },
  { id: 'C', labelKey: 'admin.group.billing', descriptionKey: 'admin.group.billing.desc' },
  { id: 'B', labelKey: 'admin.group.channels', descriptionKey: 'admin.group.channels.desc' },
  { id: 'D', labelKey: 'admin.group.skills', descriptionKey: 'admin.group.skills.desc' },
  { id: 'E', labelKey: 'admin.group.ecommerce', descriptionKey: 'admin.group.ecommerce.desc' },
  { id: 'G', labelKey: 'admin.group.notices', descriptionKey: 'admin.group.notices.desc' },
  { id: 'F', labelKey: 'admin.group.settings', descriptionKey: 'admin.group.settings.desc' },
] as const

export const GROUP_IDS: readonly GroupId[] = GROUPS.map((group) => group.id)

export function groupById(id: GroupId): GroupMeta {
  return GROUPS.find((group) => group.id === id) ?? GROUPS[0]!
}

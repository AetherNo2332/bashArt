import type { GroupId } from '../types'

/**
 * 八组导航定义：侧栏分组、顺序、文案 key 都从这份表派生。
 * 侦察报告 §1 分组：A 用户/权限、B 渠道/模型、C 支付/额度、D 技能/扩展、
 * F 系统设置、G 公告/资源/记忆、H 分析看板、M 邮件服务（E 电商配置已退役）。
 */

export interface GroupMeta {
  id: GroupId
  labelKey: string
  descriptionKey: string
}

export const GROUPS: readonly GroupMeta[] = [
  { id: 'A', labelKey: 'admin.group.users', descriptionKey: 'admin.group.users.desc' },
  { id: 'B', labelKey: 'admin.group.channels', descriptionKey: 'admin.group.channels.desc' },
  { id: 'C', labelKey: 'admin.group.billing', descriptionKey: 'admin.group.billing.desc' },
  { id: 'D', labelKey: 'admin.group.skills', descriptionKey: 'admin.group.skills.desc' },
  { id: 'F', labelKey: 'admin.group.settings', descriptionKey: 'admin.group.settings.desc' },
  { id: 'G', labelKey: 'admin.group.notices', descriptionKey: 'admin.group.notices.desc' },
  { id: 'H', labelKey: 'admin.group.analytics', descriptionKey: 'admin.group.analytics.desc' },
  { id: 'M', labelKey: 'admin.group.mail', descriptionKey: 'admin.group.mail.desc' },
] as const

export const GROUP_IDS: readonly GroupId[] = GROUPS.map((group) => group.id)

export function groupById(id: GroupId): GroupMeta {
  return GROUPS.find((group) => group.id === id) ?? GROUPS[0]!
}

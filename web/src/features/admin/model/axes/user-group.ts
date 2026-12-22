/**
 * 轴：用户分组与渠道授权。
 *
 * 归属：分组目录能力端口（当前由 logicalmodel 能力包的分组目录供给）。
 *
 * 归属判定：分组是一条权限/配额策略事实（分组渠道授权、模型覆盖、比例基点），与用户账户事实不是同一份数据；分组写轴与授权读轴同属分组所有者。
 *
 * 可用性表达：分组渠道授权读轴未接通 / 读取失败返回 UserGroupUnavailable（null）——「读取失败 ≠ 没有授权」；分组列表读轴失败抛错。
 *
 * 失败语义：写轴返回分类化回执 AdminActionResult；授权读轴 null 表示不可用。
 */

import type {
  AdminListPage,
  AdminRow,
  AdminUserGroupDraft,
} from '../types'
import type {
  AdminActionResult,
} from './shared'

/** 用户分组轴的「未接通 / 读取失败」值：null（不得当作空授权）。 */
export type UserGroupUnavailable = null

/** 用户分组与渠道授权轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface UserGroupPorts {
  listUserGroups(): Promise<AdminListPage<AdminRow>>
  createUserGroup(input: AdminUserGroupDraft): Promise<AdminActionResult>
  updateUserGroup(id: string, input: AdminUserGroupDraft): Promise<AdminActionResult>
  deleteUserGroup(id: string): Promise<AdminActionResult>
  listUserGroupChannels(groupId: string): Promise<string[] | UserGroupUnavailable>
  updateUserGroupChannels(groupId: string, channelIds: string[]): Promise<AdminActionResult>
}

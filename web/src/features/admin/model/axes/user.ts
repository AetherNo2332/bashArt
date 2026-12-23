/**
 * 轴：用户账户。
 *
 * 归属：identity 能力包管理目录（/admin/users）。
 *
 * 归属判定：用户账户的目录读取、单条详情与写操作共享同一份账户事实与同一套启停规则；用户分组是权限面事实，另有所有者，另立一轴。
 *
 * 可用性表达：单实体读轴（getUserDetail）未接通返回 UserUnavailable（null）；列表读轴 listUsers 未接通回退是空页，真实链路失败直接抛错——列表读轴不返回 null。
 *
 * 失败语义：写轴返回分类化回执 AdminActionResult；批量停用返回 AdminBulkDisableResult；读轴失败抛错，不返回半成品。
 *
 * 列表读轴收窄依据（2026-12-22）：两份实现都不返回 null——真实实现 app/adapters/admin-capability-ports.ts:1560 恒返回 {rows,total,page}（identityAdmin.listUsers 失败即抛错上抛，无 catch 转 null）；未接通回退 features/admin/api/unavailable-ports.ts:119 用 emptyPage 返回空页。原 | null 属类型偷懒，已收窄为非 null。
 */

import type {
  AdminBulkDisableResult,
  AdminListPage,
  AdminRow,
  AdminUserDetailView,
  AdminUserDraft,
  AdminUserQuery,
  AdminUserUpdateDraft,
} from '../types'
import type {
  AdminActionResult,
} from './shared'

/** 用户账户轴的「未接通」值：单实体读轴未接通时返回 null（不是「用户不存在」）。 */
export type UserUnavailable = null

/** 用户账户轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface UserPorts {
  listUsers(query?: AdminUserQuery): Promise<AdminListPage<AdminRow>>
  getUserDetail(userId: string): Promise<AdminUserDetailView | UserUnavailable>
  createUser(req: AdminUserDraft): Promise<AdminActionResult>
  updateUser(userId: string, req: AdminUserUpdateDraft): Promise<AdminActionResult>
  disableUser(userId: string): Promise<AdminActionResult>
  bulkDisableUsers(userIds: string[]): Promise<AdminBulkDisableResult>
}

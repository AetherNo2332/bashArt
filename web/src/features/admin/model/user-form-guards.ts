import type { AdminCurrentActor } from './types'

/**
 * 用户表单「自我编辑」纯判定谓词（U2）。
 *
 * 自我编辑限制（前端侧拦选项，后端仍有最后管理员保护兜底）：
 * - 不能停用自己的账号（禁 self-disable）；
 * - 已是管理员时不能把自己降级出管理员（禁 self 把角色从 admin 降走）。
 *
 * 本模块只做无 IO 的选项锁定判定，不读会话、不发请求；当前管理员快照由装配层经 props 注入。
 */

/** 自我编辑时禁止切到的状态值。 */
export const SELF_FORBIDDEN_STATUS = 'disabled'

/** 管理员角色词表；自我降级保护只对当前管理员生效。 */
export const ADMIN_ROLE = 'admin'

/** 自我编辑判定：目标用户即当前会话管理员（actor 缺省视为非自我，不锁任何选项）。 */
export function isSelfTarget(actor: AdminCurrentActor | undefined, targetUserId: string): boolean {
  if (actor === undefined || actor.userId === '') return false
  return targetUserId !== '' && actor.userId === targetUserId
}

/** 自我编辑时锁定的状态选项集合：只能保持 active。 */
export function lockedStatusOptions(selfTarget: boolean): ReadonlySet<string> {
  return selfTarget ? new Set([SELF_FORBIDDEN_STATUS]) : new Set()
}

/** 自我编辑且当前为管理员时锁定的角色选项：不能把自己移出管理员。 */
export function lockedRoleOptions(selfTarget: boolean, currentRole: string): ReadonlySet<string> {
  if (!selfTarget || currentRole !== ADMIN_ROLE) return new Set()
  return new Set(['user', 'member'])
}

/**
 * 轴：技能、工具与经验库。
 *
 * 归属：skills / tools 能力包（工作台工具、技能与分类）与 agent 经验库（教训库）。
 *
 * 归属判定：都是「Agent 可用能力素材目录」，只读、无写规则；逐条拆成多条读轴并不会多出第二个所有者来守。
 *
 * 可用性表达：全部读轴未接通时是空页回退；失败抛错。
 *
 * 失败语义：失败抛错，不返回 null。
 */

import type {
  AdminListPage,
  AdminRow,
} from '../types'

/** 技能、工具与经验库轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface SkillToolPorts {
  listWorkbenchTools(): Promise<AdminListPage<AdminRow>>
  listSkills(): Promise<AdminListPage<AdminRow>>
  listSkillCategories(): Promise<AdminListPage<AdminRow>>
  listAgentLessons(): Promise<AdminListPage<AdminRow>>
}

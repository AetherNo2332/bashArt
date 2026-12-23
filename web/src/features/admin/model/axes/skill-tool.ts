/**
 * 轴：技能、工具与提示素材。
 *
 * 归属：skills / tools 能力包（插件、工作台工具、姿态库、技能与分类、提示模板）与 agent 经验库。
 *
 * 归属判定：都是「Agent 可用能力素材目录」，只读、无写规则；逐条拆成五条读轴并不会多出第二个所有者来守。
 *
 * 可用性表达：全部读轴未接通时是空页回退；失败抛错。
 *
 * 失败语义：失败抛错，不返回 null。
 */

import type {
  AdminAgentSkillDefaultsResult,
  AdminAgentSkillDefaultsSnapshot,
  AdminAgentSkillDefaultsUpdateDraft,
  AdminListPage,
  AdminRow,
  AdminSkillCurationResult,
  AdminSkillCurationSnapshot,
  AdminSkillCurationUpdateDraft,
  AdminSkillDefaultScope,
  AdminSkillDetail,
  AdminSkillDetailResult,
  AdminSkillFilesResult,
  AdminSkillFilesSaveResult,
  AdminSkillQuery,
  AdminSkillSaveFilesDraft,
  AdminSkillStatus,
  AdminSkillSummaryResult,
  AdminSkillUpdateDraft,
} from '../types'
import type { AdminActionResult } from './shared'

/** 技能、工具与提示素材轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface SkillToolPorts {
  listPlugins(): Promise<AdminListPage<AdminRow>>
  listWorkbenchTools(): Promise<AdminListPage<AdminRow>>
  listPoseLibrary(): Promise<AdminListPage<AdminRow>>
  listSkills(query?: AdminSkillQuery): Promise<AdminListPage<AdminRow>>
  getAdminSkill(id: string): Promise<AdminSkillDetail | null>
  updateAdminSkill(id: string, draft: AdminSkillUpdateDraft): Promise<AdminSkillDetailResult>
  updateAdminSkillStatus(
    id: string,
    status: AdminSkillStatus,
    expectedRevision?: number,
  ): Promise<AdminSkillSummaryResult>
  deleteAdminSkill(id: string): Promise<AdminActionResult>
  readAdminSkillFiles(id: string): Promise<AdminSkillFilesResult | null>
  saveAdminSkillFiles(id: string, draft: AdminSkillSaveFilesDraft): Promise<AdminSkillFilesSaveResult>
  getAdminCuration(): Promise<AdminSkillCurationSnapshot | null>
  updateAdminCuration(draft: AdminSkillCurationUpdateDraft): Promise<AdminSkillCurationResult>
  getAgentSkillDefaults(scope?: AdminSkillDefaultScope): Promise<AdminAgentSkillDefaultsSnapshot | null>
  updateAgentSkillDefaults(draft: AdminAgentSkillDefaultsUpdateDraft): Promise<AdminAgentSkillDefaultsResult>
  listSkillCategories(): Promise<AdminListPage<AdminRow>>
  listPromptTemplates(): Promise<AdminListPage<AdminRow>>
  listAgentLessons(): Promise<AdminListPage<AdminRow>>
}

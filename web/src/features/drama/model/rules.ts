/**
 * drama 模型层门面：只聚合各不变量子模块的再导出，不含实现、不含分支。
 *
 * 子模块按不变量分：
 * - projects.rules：项目列表筛选 / 排序 / 计数 + 项目摘要派生
 * - episodes.rules：剧集阶段投影与集级派生
 * - cast.rules：设定条目分组
 * - draft.rules：创建表单草稿的可提交性
 * - inbox.rules：收件箱与任务队列的展示口径
 * - lifecycle.rules：项目级 / 集级下一步动作
 * - prompt.rules：提示词快照正文读取
 * - errors.rules：写操作失败的机器可读分类
 * - limits：drama 限额表（值来自后端生成物，非手写清单）
 *
 * 共享值类型（DramaTone）、状态运行期清单（PROJECT_STATUSES）与文案键映射（projectStatusKey）
 * 的归属是 types / labels，不属于任何规则子模块，这里只做再导出。
 */

/* 项目 */
export type { ProjectFilter } from './projects.rules'
export {
  countByStatus,
  emptyProjectFilter,
  filterProjects,
  projectProgress,
  projectStatusTone,
  sortProjects,
} from './projects.rules'

/* 剧集 */
export {
  episodeActiveStage,
  episodeProgress,
  episodeReady,
  episodeStageTones,
  filterEpisodes,
  stageKeys,
  tonesForStage,
} from './episodes.rules'

/* 设定 */
export { castKinds, groupCast } from './cast.rules'

/* 草稿 */
export type { DraftIssue } from './draft.rules'
export {
  canCreate,
  draftIssues,
  initialDraft,
  splitSource,
  unavailableQuote,
} from './draft.rules'

/* 收件箱与队列 */
export { inboxCount, inboxTone, queueStatusTone, sortQueue } from './inbox.rules'

/* 生命周期 */
export { episodeActions, lifecycle } from './lifecycle.rules'

/* 提示词 */
export { promptText } from './prompt.rules'

/* 错误分类 */
export { failureReason } from './errors.rules'

/* 限额表（值来自后端生成物） */
export { DRAMA_LIMITS } from './limits'

/* 共享值类型与文案键映射（归属 types / labels） */
export type { DramaTone } from './types'
export { PROJECT_STATUSES } from './types'
export { projectStatusKey } from './labels'

/**
 * 轴：任务运行策略（task.policy）。
 *
 * 归属：task 能力包（worker 并发 / 单账号活跃任务上限 / 按任务类型的执行超时）。
 *
 * 归属判定：策略文档是任务运行时唯一的限额真源；任务列表 / 详情 / 日志属于其它 task 轴，与本轴分开。
 *
 * 可用性表达：策略读轴未接通或失败返回 TaskPolicyUnavailable（null），不当作默认策略。
 *
 * 失败语义：保存 / 恢复默认返回 AdminWriteResult（冲突以 kind='conflict' 表达）。
 */

import type { AdminTaskPolicy, AdminTaskPolicySnapshot } from '../types'
import type { AdminWriteResult } from './shared'

/** 策略轴的「未接通 / 读取失败」值：null（不当作空策略）。 */
export type TaskPolicyUnavailable = null

/** 任务运行策略轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface TaskPolicyPorts {
  getTaskPolicy(): Promise<AdminTaskPolicySnapshot | TaskPolicyUnavailable>
  saveTaskPolicy(policy: AdminTaskPolicy, expectedRevision: number): Promise<AdminWriteResult>
  resetTaskPolicy(expectedRevision: number): Promise<AdminWriteResult>
}

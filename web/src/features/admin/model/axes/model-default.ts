/**
 * 轴：系统默认模型（logicalmodel 能力包的 system 作用域默认指针）。
 *
 * 归属：logicalmodel 能力包（`GET /admin/model-defaults?scope=system` 读、
 * `PUT /admin/model-defaults` 按 capability 槽位做 revision-CAS 写）。
 * 用户级覆盖属于 account 域（`/api/model-defaults`），与本轴分开。
 *
 * 可用性表达：读轴未接通 / 失败返回 ModelDefaultsUnavailable（null），不当作空默认。
 *
 * 失败语义：保存返回 AdminWriteResult（CAS 冲突以 kind='conflict' 表达）；
 * 后端没有 system 默认的重置 / 删除端点，故本轴不声明 reset。
 */

import type { AdminModelDefaultsView } from '../types'
import type { AdminWriteResult } from './shared'

/** 读轴的「未接通 / 读取失败」值：null（不当作“全部未设置”）。 */
export type ModelDefaultsUnavailable = null

/** 系统默认模型轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface ModelDefaultsPorts {
  /** 读 system 作用域已存默认 + 后台模型候选；未接通 / 失败返回 null。 */
  getModelDefaults(): Promise<AdminModelDefaultsView | ModelDefaultsUnavailable>
  /** 写单个 capability 槽位；`expectedRevision` 取该槽位当前 revision（未设置过为 0）。 */
  saveModelDefault(
    capability: string,
    modelId: string,
    expectedRevision: number,
  ): Promise<AdminWriteResult>
}

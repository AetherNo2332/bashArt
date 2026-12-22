/**
 * 轴：卸载与删除作业。
 *
 * 归属：assets 能力包的 outbox 作业队列。
 *
 * 归属判定：作业队列是资源目录的异步派生面，状态机与分页查询规则独立于资源目录本身。
 *
 * 可用性表达：未接通或失败返回 AssetJobUnavailable（null），不造空作业页。
 *
 * 失败语义：读轴 null = 不可用。
 */

import type {
  AdminListPage,
  AdminStorageJobQuery,
  AdminStorageJobRow,
} from '../types'

/** 存储作业轴的「未接通 / 读取失败」值：null（不当作空作业页）。 */
export type AssetJobUnavailable = null

/** 卸载与删除作业轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface AssetJobPorts {
  listOffloadJobs(query?: AdminStorageJobQuery): Promise<AdminListPage<AdminStorageJobRow> | AssetJobUnavailable>
  listDeletionJobs(query?: AdminStorageJobQuery): Promise<AdminListPage<AdminStorageJobRow> | AssetJobUnavailable>
}

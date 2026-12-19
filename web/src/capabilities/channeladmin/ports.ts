/**
 * channeladmin 调用日志能力包客户端端口（按能力轴拆分，不打包依赖袋）。
 *
 * - 一条能力轴一个接口；消费方只注入自己需要的端口；
 * - 端口参数 / 返回值只收本包自有类型（`contracts.ts`），不引用 features / app /
 *   其它能力包类型；
 * - 端口只声明形状，不含 IO 实现；真实 HTTP 适配在 `adapter.ts`。
 */

import type { CallLogPage, CallLogQuery, CallLogRecord, CallLogStats } from './contracts'

/** 调用日志管理员读轴：分页列表、详情、聚合统计与 CSV 导出（非管理员 403）。 */
export interface CallLogAdminReadPort {
  listLogs(query?: CallLogQuery, signal?: AbortSignal): Promise<CallLogPage>
  logDetail(id: string, signal?: AbortSignal): Promise<CallLogRecord>
  logStats(query?: CallLogQuery, signal?: AbortSignal): Promise<CallLogStats>
  exportLogsCsv(query?: CallLogQuery, signal?: AbortSignal): Promise<Blob>
}

/**
 * audit 能力包客户端端口（按能力轴拆分，不打包依赖袋）。
 *
 * - 一条能力轴一个接口；消费方只注入自己需要的端口；
 * - 端口参数 / 返回值只收本包自有类型（`contracts.ts`），不引用 features / app /
 *   其它能力包类型；
 * - 端口只声明形状，不含 IO 实现；真实 HTTP 适配在 `adapter.ts`。
 */

import type { AuditListResult, AuditLogQuery } from './contracts'

/** 审计台账读轴：后台分页查询治理事件与身份事件（非管理员 403，由后端会话判定）。 */
export interface AuditLogPort {
  /**
   * 分页读取台账条目。
   * @param query 筛选条件；空字段不下发对应 query 参数。
   * @param signal 取消信号，原样透传给注入的 fetch 实现。
   * @returns 投影后的条目与总数；失败抛分类化 `AuditError`，不返回 null。
   */
  list(query?: AuditLogQuery, signal?: AbortSignal): Promise<AuditListResult>
}

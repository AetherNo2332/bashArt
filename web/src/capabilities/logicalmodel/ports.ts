/**
 * logicalmodel 能力包客户端端口（按能力轴拆分，不打包依赖袋）。
 *
 * - 一条能力轴一个接口；消费方只注入自己需要的端口；
 * - 端口参数 / 返回值只收本包自有类型（`contracts.ts`），不引用 features / app /
 *   其它能力包类型；
 * - 端口只声明形状，不含 IO 实现；真实 HTTP 适配在 `adapter.ts`。
 */

import type { UserGroup } from './contracts'

/** 用户分组读轴：后台读取全量分组目录（非管理员 403，由后端会话判定）。 */
export interface GroupDirectoryPort {
  /**
   * 读取分组目录。
   * @param signal 取消信号，原样透传给注入的 fetch 实现。
   * @returns 分组投影数组；失败抛分类化 `LogicalModelError`，不返回 null。
   */
  listGroups(signal?: AbortSignal): Promise<UserGroup[]>
}

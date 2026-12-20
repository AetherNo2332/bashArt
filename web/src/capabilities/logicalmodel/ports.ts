import type { AdminModelDTO, UserGroup } from './contracts'

/**
 * logicalmodel 后台模型读轴端口（注入端口，不直连 services）。
 *
 * 本轮接通只读：后台模型目录投影。模型目录归属、归档、revision 写路径不在此端口。
 */
export interface LogicalModelAdminPort {
  /** 列出后台可见的活跃模型投影；signal 用于透传取消。 */
  listModels(signal?: AbortSignal): Promise<AdminModelDTO[]>
}

/** 用户分组读轴：后台读取全量分组目录（非管理员 403，由后端会话判定）。 */
export interface GroupDirectoryPort {
  /**
   * 读取分组目录。
   * @param signal 取消信号，原样透传给注入的 fetch 实现。
   * @returns 分组投影数组；失败抛分类化 `LogicalModelError`，不返回 null。
   */
  listGroups(signal?: AbortSignal): Promise<UserGroup[]>
}

import type { AdminModelDTO } from './contracts'

/**
 * logicalmodel 后台模型读轴端口（注入端口，不直连 services）。
 *
 * 本轮接通只读：后台模型目录投影。模型目录归属、归档、revision 写路径不在此端口。
 */
export interface LogicalModelAdminPort {
  /** 列出后台可见的活跃模型投影。 */
  listModels(): Promise<AdminModelDTO[]>
}

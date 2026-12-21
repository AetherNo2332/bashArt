import type {
  AdminModelDTO,
  LogicalModelDTO,
  LogicalModelDetailDTO,
  UserGroup,
  UserGroupWriteInput,
} from './contracts'

/**
 * logicalmodel 后台模型读轴端口（注入端口，不直连 services）。
 *
 * 本轮接通只读：后台模型目录投影。模型目录归属、归档、revision 写路径不在此端口。
 */
export interface LogicalModelAdminPort {
  /** 列出后台可见的活跃模型投影；signal 用于透传取消。 */
  listModels(signal?: AbortSignal): Promise<AdminModelDTO[]>
}

/**
 * 公共模型目录读轴：`GET /api/models` 与 `GET /api/models/{code}`。
 *
 * 与 `LogicalModelAdminPort` 分开：公共目录不要求管理员，返回字段更完整，
 * 供 workbench / creation 等消费方读取真实模型候选；不承载后台写路径。
 */
export interface LogicalModelCatalogPort {
  /** 列出公共模型目录；后端仅排除归档行，`enabled` / `capability` 由消费方按需过滤。 */
  listCatalog(signal?: AbortSignal): Promise<LogicalModelDTO[]>
  /**
   * 按 code 读取公共模型详情（含 active revision 与 routes，若可读）。
   * 失败抛分类化 `LogicalModelError`，不返回 null / 假详情。
   */
  getCatalogModel(code: string, signal?: AbortSignal): Promise<LogicalModelDetailDTO>
}

/** 用户分组写轴：后台新建 / 编辑 / 删除分组（非管理员 403，由后端会话判定）。 */
export interface GroupDirectoryWritePort {
  /** 新建分组；后端校验 code 唯一、名称非空。 */
  createGroup(input: UserGroupWriteInput, signal?: AbortSignal): Promise<UserGroup>
  /** 按 id 更新分组；`default` code 受后端保护。 */
  updateGroup(id: string, input: UserGroupWriteInput, signal?: AbortSignal): Promise<UserGroup>
  /** 按 id 删除分组；`default` 分组受后端保护。 */
  deleteGroup(id: string, signal?: AbortSignal): Promise<void>
}

/** 用户分组目录轴：后台读取全量分组目录（非管理员 403，由后端会话判定）。 */
export interface GroupDirectoryPort {
  /**
   * 读取分组目录。
   * @param signal 取消信号，原样透传给注入的 fetch 实现。
   * @returns 分组投影数组；失败抛分类化 `LogicalModelError`，不返回 null。
   */
  listGroups(signal?: AbortSignal): Promise<UserGroup[]>
}

/** 目录读轴 + 分组写轴聚合；app 可按需取其中任一轴注入。 */
export interface GroupDirectoryAdminPort extends GroupDirectoryPort, GroupDirectoryWritePort {}

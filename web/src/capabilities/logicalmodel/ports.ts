import type {
  AdminModelDTO,
  AdminLogicalModelDetailDTO,
  LogicalModelDTO,
  LogicalModelDetailDTO,
  LogicalModelPriceSKUDTO,
  LogicalModelRevisionDTO,
  LogicalModelRouteDTO,
  LogicalModelWriteInput,
  FrontendModelSummaryDTO,
  LogicalModelSimulationIntentDTO,
  LogicalModelSimulationResultDTO,
  ModelDefaultSettingView,
  ModelDefaultView,
  LogicalPriceSKUWriteInput,
  LogicalRevisionPublishInput,
  LogicalRouteWriteInput,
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
 * 逻辑模型后台写轴：模型 CRUD + 发布修订 + 路由 / 价格 SKU save/delete。
 * 全部走 `/admin/*` 管理员端点（非管理员 403，由后端会话判定）；失败抛分类化 `LogicalModelError`。
 */
export interface LogicalModelAdminWritePort {
  /** 新建模型；code 唯一、name 非空、capability ∈ {text,image,video,audio}，冲突 ErrConflict。 */
  createModel(input: LogicalModelWriteInput, signal?: AbortSignal): Promise<LogicalModelDTO>
  /** 按 id 更新模型；后端强制 body.ID=路径 id。 */
  updateModel(id: string, input: LogicalModelWriteInput, signal?: AbortSignal): Promise<LogicalModelDTO>
  /** 按 id 归档模型（软删除）；成功后返回 void。 */
  archiveModel(id: string, signal?: AbortSignal): Promise<void>
  /** 为模型发布一条不可变修订；空串字段由后端补 `{}`。 */
  publishRevision(
    modelId: string,
    input: LogicalRevisionPublishInput,
    signal?: AbortSignal,
  ): Promise<LogicalModelRevisionDTO>
  /** 保存路由（新建或更新）；channel_model_id / revision_id 非空、weight>0。 */
  saveRoute(input: LogicalRouteWriteInput, signal?: AbortSignal): Promise<LogicalModelRouteDTO>
  /** 按 id 删除路由；成功后返回 void。 */
  deleteRoute(id: string, signal?: AbortSignal): Promise<void>
  /** 保存价格 SKU（新建或更新）；revision_id / code 非空、价格非负。 */
  savePriceSKU(input: LogicalPriceSKUWriteInput, signal?: AbortSignal): Promise<LogicalModelPriceSKUDTO>
  /** 按 id 删除价格 SKU；成功后返回 void。 */
  deletePriceSKU(id: string, signal?: AbortSignal): Promise<void>
}

/** 线路匹配模拟读轴：只读诊断，不派发生成请求。 */
export interface LogicalModelSimulationPort {
  simulateModel(
    modelId: string,
    intent: LogicalModelSimulationIntentDTO,
    signal?: AbortSignal,
  ): Promise<LogicalModelSimulationResultDTO>
}

/** 逻辑模型后台详情读轴：一次取回模型 + 可选 active revision + 路由 + 价格 SKU + 可用性投影。 */
export interface LogicalModelAdminDetailPort {
  /** 按 id 读取后台详情；routes / price_skus 缺字段或 null 归一化为 `[]`。 */
  getAdminModelDetail(id: string, signal?: AbortSignal): Promise<AdminLogicalModelDetailDTO>
}

/**
 * 公共模型目录读轴：`GET /api/models` 与 `GET /api/models/{code}`。
 *
 * 与 `LogicalModelAdminPort` 分开：公共目录不要求管理员，返回字段更完整，
 * 供 workbench / creation 等消费方读取真实模型候选；不承载后台写路径。
 */
export interface LogicalModelCatalogPort {
  /** 列出公共模型目录摘要；合格集隐含启用，消费方按 `capability` 过滤，不再读启停态。 */
  listCatalog(signal?: AbortSignal): Promise<FrontendModelSummaryDTO[]>
  /**
   * 按 code 读取公共模型详情（含 active revision 与 routes，若可读）。
   * 失败抛分类化 `LogicalModelError`，不返回 null / 假详情。
   */
  getCatalogModel(code: string, signal?: AbortSignal): Promise<LogicalModelDetailDTO>
}

/**
 * 模型默认设定读写轴：当前登录用户的解析结果 `GET /api/model-defaults`
 * 与 user 级写回 `PUT /api/model-defaults`（后端强制 scope=user，body 里的 scope 被忽略）。
 *
 * system 级默认只经 getDefault 的 scope 投影只读展示，本端口不提供 system 写轴；
 * 模型候选来自 `LogicalModelCatalogPort.listCatalog`，不在此重复目录规则。
 */
export interface LogicalModelDefaultsPort {
  /** 读取当前用户的有效默认（user → system → found=false）；revision 供下一次 CAS 写回。 */
  getDefault(capability: string, signal?: AbortSignal): Promise<ModelDefaultView>
  /** 写 user 级默认；`expectedRevision` 为 CAS 期望版本（新建为 0），失败抛分类化 `LogicalModelError`。 */
  setDefault(
    capability: string,
    modelId: string,
    expectedRevision: number,
    signal?: AbortSignal,
  ): Promise<ModelDefaultView>
}

/**
 * 系统默认模型管理轴：`GET /admin/model-defaults?scope=system` 与
 * `PUT /admin/model-defaults`（管理员端点，按 capability 槽位做 revision-CAS 写）。
 *
 * 与 `LogicalModelDefaultsPort` 分开：后者是当前登录用户的解析结果与 user 级写回，
 * 本轴只读写 system 作用域，普通用户不可达（非管理员 403，由后端会话判定）。
 * 后端没有 system 默认的删除 / 重置端点，故本轴不提供 reset。
 */
export interface LogicalModelDefaultsAdminPort {
  /** 列出 system 作用域的已存默认行（每个 capability 至多一行）；失败抛分类化 `LogicalModelError`。 */
  listSystemDefaults(signal?: AbortSignal): Promise<ModelDefaultSettingView[]>
  /**
   * 写 system 作用域的单个 capability 槽位；模型须存在、启用且 capability 匹配，
   * 否则后端 ErrDefaultModelInvalid；`expectedRevision` 为 CAS 期望版本（未设置过为 0）。
   */
  setSystemDefault(
    capability: string,
    modelId: string,
    expectedRevision: number,
    signal?: AbortSignal,
  ): Promise<ModelDefaultSettingView>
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

/**
 * 分组显式渠道授权轴：读取 / 替换 `user_group_channels`。
 * 与分组 CRUD 分开：`all_channels=true` 时授权仍可能存在但不参与路由过滤，
 * 关闭全渠道后恢复生效，因此读写单独成轴，避免编辑分组时顺带改写授权。
 */
export interface GroupChannelGrantPort {
  /** 读取分组当前显式渠道授权（id 列表）；失败抛分类化 `LogicalModelError`。 */
  listGroupChannels(groupId: string, signal?: AbortSignal): Promise<string[]>
  /** 以给定 channel id 集合整体替换分组显式授权；空数组即清空。 */
  replaceGroupChannels(groupId: string, channelIds: string[], signal?: AbortSignal): Promise<void>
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

/** 目录读轴 + 分组写轴 + 渠道授权轴聚合；app 可按需取其中任一轴注入。 */
export interface GroupDirectoryAdminPort
  extends GroupDirectoryPort,
    GroupDirectoryWritePort,
    GroupChannelGrantPort {}

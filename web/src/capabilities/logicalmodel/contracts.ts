/**
 * logicalmodel 能力包 wire 合同（公共模型目录 + 后台模型投影 + 用户分组读轴）。
 *
 * 对齐口径：
 * - wire DTO 由后端声明生成物提供，落点 `./generated/contracts.ts`（`// Code generated`
 *   标记，真源 `backend/capability/logicalmodel/api/contract.go`）；本文件以 `*Wire`
 *   别名转发，DTO 投影派生自 wire 别名，不再手写 wire 字段清单；
 * - 本文件保留前端 camelCase 写表单 / 端口投影与分类化错误；
 * - 不含目录归属规则；适配器负责 DTO ↔ 端口类型翻译。
 */

// ---------------------------------------------------------------------------
// wire DTO（转发自生成物；字段名与后端 Go json tag 一致）
// ---------------------------------------------------------------------------

import type {
  AdminModelDetail as AdminModelDetailWire,
  AdminModelView as AdminModelViewWire,
  AdminRouteView as AdminRouteViewWire,
  FrontendModelDetail as FrontendModelDetailWire,
  FrontendModelSummary as FrontendModelSummaryWire,
  GroupOverride as GroupOverrideWireGen,
  LogicalModel as LogicalModelWire,
  ModelDefaultResolve as ModelDefaultResolveWireGen,
  ModelDefaultRow as ModelDefaultRowWireGen,
  PriceSKU as PriceSKUWireGen,
  Revision as RevisionWire,
  Route as RouteWire,
  SimulationCandidate as SimulationCandidateWire,
  SimulationIntent as SimulationIntentWire,
  SimulationResult as SimulationResultWire,
  UserGroup as UserGroupWireGen,
} from './generated/contracts'

export type {
  AdminModelDetailWire,
  AdminModelViewWire,
  AdminRouteViewWire,
  FrontendModelDetailWire,
  FrontendModelSummaryWire,
  LogicalModelWire,
  ModelDefaultResolveWireGen,
  ModelDefaultRowWireGen,
  PriceSKUWireGen,
  RevisionWire,
  RouteWire,
  SimulationCandidateWire,
  SimulationIntentWire,
  SimulationResultWire,
}

// ---------------------------------------------------------------------------
// 模型目录 / 详情投影（派生自 wire 别名）
// ---------------------------------------------------------------------------

/** 公共模型目录行（`GET /api/models`，后端 `api.LogicalModel`）。 */
export type LogicalModelDTO = LogicalModelWire

/** 公共模型目录摘要行（`GET /api/models`）；不下发价格、revision 指针、图标 / 描述与启停态。 */
export type FrontendModelSummaryDTO = FrontendModelSummaryWire

/** 公共模型详情内嵌的 revision（`GET /api/models/{code}` → `revision`）。 */
export type LogicalModelRevisionDTO = RevisionWire

/** 公共模型详情内嵌的路由行（`GET /api/models/{code}` → `routes`）。 */
export type LogicalModelRouteDTO = RouteWire

/** 后台详情 / 目录投影里的单条线路可用性事实（后端 `api.AdminRouteView`）。 */
export type AdminLogicalModelRouteDTO = AdminRouteViewWire

/** 后台价格 SKU wire（后端 `api.PriceSKU`，price_skus 行）。 */
export type LogicalModelPriceSKUDTO = PriceSKUWireGen

/**
 * 后台模型详情投影（`GET /admin/logical-models/{id}/detail`）。
 * 可用性事实由后端 simulation.Project 同一遍投影给出；适配器只做数组归一与原样透传。
 */
export type AdminLogicalModelDetailDTO = Omit<AdminModelDetailWire, 'model' | 'routes'> & {
  model: LogicalModelDTO
  routes: AdminLogicalModelRouteDTO[]
}

/**
 * 公共模型详情（`GET /api/models/{code}`）专用。
 *
 * 生成物 `FrontendModelDetail` 仅含 `model / revision? / routes?`；公共端点不下发
 * `price_skus`（老站定价展示缺口若立项再升 wire 并标 owner / 里程碑），前端投影
 * 预留 `price_skus: []`，不从公共 wire 读取。
 */
export type LogicalModelDetailDTO = Omit<FrontendModelDetailWire, 'routes'> & {
  routes?: LogicalModelRouteDTO[]
  /** 公共详情预留空 SKU 集合；公共 wire 暂不下发，不得填充后端价格事实。 */
  price_skus: LogicalModelPriceSKUDTO[]
}

/** 后台模型投影行（`GET /admin/logical-models`，不含归档行）。 */
export type AdminModelDTO = AdminModelViewWire

/** 线路模拟意图：后端只接受 capability / operation / input，不接受 options。 */
export type LogicalModelSimulationIntentDTO = SimulationIntentWire

/** 模拟候选项投影。 */
export type LogicalModelSimulationCandidateDTO = SimulationCandidateWire

/** `POST /admin/logical-models/{id}/simulate` 只读诊断结果。 */
export type LogicalModelSimulationResultDTO = SimulationResultWire

// ---------------------------------------------------------------------------
// 用户分组 wire 与投影
// ---------------------------------------------------------------------------

/** 单模型倍率覆盖 wire（后端 `api.GroupOverride`，snake_case 键）。 */
export type GroupOverrideWire = GroupOverrideWireGen

/**
 * 一个用户分组 wire（后端 `UserGroup`）。
 * 四事实 `channel_ids / is_default / override_count / user_count` 由后端投影下发；
 * `model_overrides` 为 omitempty 可选，序列化空数组落 `[]`、不落 null。
 */
export type UserGroupWire = Omit<UserGroupWireGen, 'model_overrides'> & {
  model_overrides?: GroupOverrideWire[]
}

/** 新建 / 编辑用户分组的写表单（admin 域 camelCase；适配器翻译成 wire snake_case）。 */
export interface UserGroupWriteInput {
  code: string
  name: string
  description: string
  badgeLabel: string
  badgeStyle: string
  sortOrder: number
  ratioBasisPoints: number
  pointsPerUsd: number
  pointsPerCny: number
  allChannels: boolean
  /** 单模型倍率覆盖；空数组等价 `[]`，后端不写 null。 */
  modelOverrides: GroupOverrideWire[]
}

/** 一个用户分组在前端的投影（camelCase；四事实随 wire 带出）。 */
export interface UserGroup {
  id: string
  code: string
  name: string
  description: string
  badgeLabel: string
  badgeStyle: string
  sortOrder: number
  ratioBasisPoints: number
  pointsPerUsd: number
  pointsPerCny: number
  allChannels: boolean
  modelOverrides: GroupOverrideWire[]
  channelIds: string[]
  isDefault: boolean
  overrideCount: number
  userCount: number
  createdAt: string
  updatedAt: string
}

// ---------------------------------------------------------------------------
// 模型默认设定 wire / 投影
// ---------------------------------------------------------------------------

/** `GET /api/model-defaults` 解析结果 wire：未设置时 found=false 且 model_id 为空串。 */
export type ModelDefaultResolveWire = ModelDefaultResolveWireGen

/** 写回 / 管理端点返回的存储行 wire（`defaultRowDTO`）。 */
export type ModelDefaultRowWire = ModelDefaultRowWireGen

/** 模型默认端口投影：revision 供下一次 CAS 写回；未设置时为 0。 */
export interface ModelDefaultView {
  modelId: string
  scope: string
  found: boolean
  revision: number
}

/** 系统级默认模型行投影（`GET/PUT /admin/model-defaults` 的 `defaultRowDTO`）。 */
export interface ModelDefaultSettingView {
  modelId: string
  scope: string
  scopeId: string
  capability: string
  revision: number
}

/** 后端 wire scope 值（对齐 api.ScopeSystem / api.ScopeUser），不是前端字段清单。 */
export const MODEL_DEFAULT_SCOPE = {
  system: 'system',
  user: 'user',
} as const

// ---------------------------------------------------------------------------
// camelCase 写表单（前端域形状，非 wire）
// ---------------------------------------------------------------------------

/** 模型写输入（admin camelCase；适配器翻译成 wire snake_case）。 */
export interface LogicalModelWriteInput {
  code: string
  name: string
  icon: string
  description: string
  capability: string
  enabled: boolean
  sortOrder: number
  pricePolicy: string
  billingMode: string
  unitPriceMicrocredits?: number
  inputTokenPriceMicrocredits?: number
  outputTokenPriceMicrocredits?: number
  cachedTokenPriceMicrocredits?: number
  cacheWriteTokenPriceMicrocredits?: number
}

/** 发布修订写输入（capability_spec / default_options 为 JSON 对象；缺省由后端归一 `{}`）。 */
export interface LogicalRevisionPublishInput {
  capabilitySpec: unknown
  defaultOptions: unknown
}

/** 路由写输入（admin camelCase；`id` 有值才下发，新建时后端忽略）。 */
export interface LogicalRouteWriteInput {
  id?: string
  logicalModelRevisionId: string
  channelModelId: string
  enabled: boolean
  priority: number
  weight: number
}

/** 价格 SKU 写输入（admin camelCase；`id` 有值才下发，新建时后端忽略）。 */
export interface LogicalPriceSKUWriteInput {
  id?: string
  logicalModelRevisionId: string
  code: string
  name: string
  selectorKey: string
  selector: unknown
  billingMode: string
  unitPriceMicrocredits: number
  inputTokenPriceMicrocredits: number
  outputTokenPriceMicrocredits: number
  cachedTokenPriceMicrocredits: number
  priority: number
  enabled: boolean
}

// ---------------------------------------------------------------------------
// 错误分类
// ---------------------------------------------------------------------------

export type LogicalModelErrorCode =
  | 'invalid'
  | 'unauthenticated'
  | 'forbidden'
  | 'route'
  | 'method'
  | 'conflict'
  | 'unavailable'
  | 'aborted'
  | 'network'
  | 'unknown'

/** 能力包分类化失败：保留 HTTP 状态与后端原始 code，不解析 message 做分支。 */
export interface LogicalModelError {
  kind: LogicalModelErrorCode
  status: number
  /** 后端原始 wire code；网络失败时为空串。 */
  code: string
  message: string
}

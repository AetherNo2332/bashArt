/**
 * 轴：模型内容目录（协议目录 + 逻辑模型）。
 *
 * 归属：protocol 能力包目录 + logicalmodel 能力包管理面。
 *
 * 归属判定：协议目录是逻辑模型 revision 的能力声明来源，二者在同一次模型编辑里被消费；逻辑模型的路由与价格 SKU 是同一条模型定义的一部分。
 *
 * 可用性表达：协议目录读轴失败抛错；逻辑模型目录 / 详情读轴未接通返回 ModelCatalogUnavailable（null），不造假目录或详情。
 *
 * 失败语义：写轴返回分类化回执 AdminWriteResult；目录 / 详情读轴 null = 不可用。
 */

import type {
  AdminListPage,
  AdminRow,
  LogicalModelDetailView,
  LogicalModelDraft,
  LogicalPriceSKUDraft,
  LogicalRevisionDraft,
  LogicalRouteDraft,
  ProtocolListQuery,
  ProtocolMetadataDTO,
} from '../types'
import type {
  AdminWriteResult,
} from './shared'

/** 模型内容目录轴的「未接通」值：null（不是「模型不存在」）。 */
export type ModelCatalogUnavailable = null

/** 模型内容目录（协议目录 + 逻辑模型）轴的端口：只含本轴操作，实现由 app 装配层注入。 */
export interface ModelCatalogPorts {
  listProtocols(query?: ProtocolListQuery): Promise<ProtocolMetadataDTO[]>
  listLogicalModels(): Promise<AdminListPage<AdminRow> | ModelCatalogUnavailable>
  createLogicalModel(input: LogicalModelDraft): Promise<AdminWriteResult>
  updateLogicalModel(id: string, input: LogicalModelDraft): Promise<AdminWriteResult>
  archiveLogicalModel(id: string): Promise<AdminWriteResult>
  publishLogicalRevision(modelId: string, input: LogicalRevisionDraft): Promise<AdminWriteResult>
  getLogicalModelDetail(id: string): Promise<LogicalModelDetailView | ModelCatalogUnavailable>
  saveLogicalRoute(input: LogicalRouteDraft): Promise<AdminWriteResult>
  deleteLogicalRoute(id: string): Promise<AdminWriteResult>
  saveLogicalPriceSKU(input: LogicalPriceSKUDraft): Promise<AdminWriteResult>
  deleteLogicalPriceSKU(id: string): Promise<AdminWriteResult>
}

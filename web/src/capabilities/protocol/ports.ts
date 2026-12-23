import type { ProtocolListQuery, ProtocolMetadataDTO } from './contracts'

/**
 * protocol 协议目录读轴（注入端口，不直连 services）。
 *
 * 本轮只含一条能力轴：读取后端协议目录出口 `GET /admin/protocols`。
 * 失败抛分类化 `ProtocolError`，不返回 null / 假目录；能力规格与选择器界面不在此端口。
 */
export interface ProtocolCatalogPort {
  /**
   * 列出协议目录元数据；可按消费面（surface）与生成能力（capability）过滤。
   * 空值 / 未定义 / 空串的查询条件由适配器省略，不下发查询串。
   */
  listProtocols(query?: ProtocolListQuery): Promise<ProtocolMetadataDTO[]>
}

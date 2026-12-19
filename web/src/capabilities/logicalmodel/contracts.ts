/**
 * logicalmodel 能力包 wire 合同（后台模型投影读面）。
 *
 * 只声明线上 JSON 形状，不含目录归属规则；适配器负责 DTO ↔ 端口类型翻译。
 */

/** 后台模型投影行（`GET /admin/logical-models`），不含归档行与原始 revision 载荷。 */
export interface AdminModelDTO {
  id: string
  code: string
  name: string
  capability: string
  enabled: boolean
  revision_sequence: number
  active_revision_id?: string
  source_channel_model_id?: string
  price_policy?: string
  billing_mode?: string
  updated_at: string
}

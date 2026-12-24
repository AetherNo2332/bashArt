/**
 * 轴：渠道模型批量写操作。
 *
 * 归属：channeladmin 能力包的 batch-delete / batch-reprice / batch-protocol 三个端点的写入语义。
 *
 * 归属判定：三条端点共用「同一事务内批量修改所选渠道模型并返回真实受影响行数」这一失败语义，
 * 与单条模型配置与规格价格档均不同；对话框由后续批次实现，本轴只提供契约与真实接线。
 *
 * 失败语义：成功返回真实 updated 计数，失败返回机器可读 kind + message，不造假成功。
 */

import type { AdminBatchResult, AdminChannelPricePatch } from '../types'

/** 渠道模型批量写轴端口。 */
export interface ModelBatchPorts {
  /** 批量软删除所选渠道模型及其价格档。 */
  batchDeleteChannelModels(ids: string[]): Promise<AdminBatchResult>
  /** 批量更新所选模型的指定价格列（nil 列保持不变）。 */
  batchRepriceChannelModels(
    ids: string[],
    patch: AdminChannelPricePatch,
  ): Promise<AdminBatchResult>
  /** 批量更新所选模型的请求协议。 */
  batchUpdateChannelModelProtocol(ids: string[], protocol: string): Promise<AdminBatchResult>
}
